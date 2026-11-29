package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"otzi-tattoo-api/internal/ai"
	"otzi-tattoo-api/internal/auth"
	"otzi-tattoo-api/internal/billing"
	"otzi-tattoo-api/internal/db"
	httpapi "otzi-tattoo-api/internal/http"
	"otzi-tattoo-api/internal/mail"
	"otzi-tattoo-api/internal/plan"
	"otzi-tattoo-api/internal/store"
)

func main() {
	ai.LoadDotEnv(".env", "../../.env")

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	envName := strings.ToLower(strings.TrimSpace(os.Getenv("OTZI_ENV")))
	if envName == "" {
		envName = "development"
	}
	jwtSecret := []byte(os.Getenv("OTZI_JWT_SECRET"))
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	allowedOrigins := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))

	var (
		authSvc     *auth.Service
		planStore   *plan.Store
		sqlDB       *sql.DB
		storageMode string
		storageInfo string
		healthCheck func(context.Context) error
		err         error
	)

	if databaseURL != "" {
		log.Printf("[SERVER] Conectando ao PostgreSQL...")
		bootCtx, bootCancel := context.WithTimeout(context.Background(), 30*time.Second)
		sqlDB, err = db.Open(bootCtx, databaseURL)
		if err != nil {
			bootCancel()
			log.Fatalf("[SERVER] failed to connect postgres: %v", err)
		}
		log.Printf("[SERVER] Executando migrations...")
		if err := db.Migrate(bootCtx, sqlDB); err != nil {
			bootCancel()
			_ = sqlDB.Close()
			log.Fatalf("[SERVER] failed to migrate postgres: %v", err)
		}
		bootCancel()
		defer sqlDB.Close()

		authSvc, err = auth.NewServiceWithRepo(db.NewAuthRepository(sqlDB), jwtSecret)
		if err != nil {
			log.Fatalf("[SERVER] failed to init postgres auth service: %v", err)
		}
		planStore = plan.NewStoreWithRepo(db.NewPlanRepository(sqlDB))
		storageMode = "postgres"
		storageInfo = "postgres (migrated)"
		healthCheck = sqlDB.PingContext
	} else {
		authDataPath := os.Getenv("OTZI_AUTH_DATA_PATH")
		if authDataPath == "" {
			authDataPath = "data/users.json"
		}
		planDataPath := os.Getenv("OTZI_PLAN_DATA_PATH")
		if planDataPath == "" {
			planDataPath = "data/plans.json"
		}
		log.Printf("[SERVER] Usando storage em arquivo local: users=%s plans=%s", authDataPath, planDataPath)
		authSvc, err = auth.NewService(authDataPath, jwtSecret)
		if err != nil {
			log.Fatalf("[SERVER] failed to init auth service: %v", err)
		}
		planStore, err = plan.NewStoreWithFile(planDataPath)
		if err != nil {
			log.Fatalf("[SERVER] failed to init plan store: %v", err)
		}
		storageMode = "file"
		storageInfo = "file (users=" + authDataPath + " plans=" + planDataPath + ")"
	}

	const jobTTL = 30 * time.Minute
	const jobCap = 200
	jobs := store.NewJobStore(jobTTL, jobCap)
	extractor := ai.NewFromEnv()
	billingSvc := billing.NewServiceFromEnv(planStore)
	mailer := mail.NewSMTPFromEnv()
	publicURL := strings.TrimSpace(os.Getenv("OTZI_PUBLIC_URL"))
	aiGlobalDailyCap := 0
	if rawCap := strings.TrimSpace(os.Getenv("OTZI_AI_GLOBAL_DAILY_CAP")); rawCap != "" {
		if parsed, convErr := strconv.Atoi(rawCap); convErr == nil && parsed > 0 {
			aiGlobalDailyCap = parsed
		}
	}
	if err := validateProductionConfig(envName, jwtSecret, databaseURL, allowedOrigins, billingSvc); err != nil {
		log.Fatalf("[SERVER] production security check failed: %v", err)
	}
	if strings.EqualFold(strings.TrimSpace(envName), "production") {
		log.Printf("[SERVER] Validação de segurança de produção: OK")
		if !mailer.IsConfigured() {
			log.Printf("[SERVER] [WARN] SMTP não configurado em produção (OTZI_SMTP_HOST/OTZI_MAIL_FROM) — recuperação de senha não enviará e-mails")
		}
	}
	handler := httpapi.NewServerWithDeps(httpapi.ServerConfig{
		Jobs:             jobs,
		Extractor:        extractor,
		Auth:             authSvc,
		Plans:            planStore,
		Billing:          billingSvc,
		Mailer:           mailer,
		PublicURL:        publicURL,
		AIGlobalDailyCap: aiGlobalDailyCap,
		StorageMode:      storageMode,
		HealthCheck:      healthCheck,
	})

	modeLabel := "deterministic"
	providerName := "none"
	if extractor != nil {
		providerName = extractor.ProviderName()
		modeLabel = "hybrid (ai_provider=" + providerName + ")"
	}
	imageModel := strings.TrimSpace(os.Getenv("OTZI_GEMINI_IMAGE_MODEL"))
	if imageModel == "" {
		imageModel = "(default)"
	}
	proImageModel := strings.TrimSpace(os.Getenv("OTZI_GEMINI_PRO_IMAGE_MODEL"))
	if proImageModel == "" {
		proImageModel = "(default)"
	}
	visionModel := strings.TrimSpace(os.Getenv("OTZI_GEMINI_VISION_MODEL"))
	if visionModel == "" {
		visionModel = "(default)"
	}
	corsInfo := allowedOrigins
	if corsInfo == "" {
		corsInfo = "*(dev)"
	}
	trustedProxies := strings.TrimSpace(os.Getenv("OTZI_TRUSTED_PROXIES"))
	proxiesInfo := "none"
	if trustedProxies != "" {
		proxiesInfo = trustedProxies
	}
	hasGeminiKey := os.Getenv("OTZI_GEMINI_API_KEY") != "" || os.Getenv("GEMINI_API_KEY") != ""
	hasCloudflareKey := (os.Getenv("OTZI_CLOUDFLARE_ACCOUNT_ID") != "" || os.Getenv("CLOUDFLARE_ACCOUNT_ID") != "") &&
		(os.Getenv("OTZI_CLOUDFLARE_API_TOKEN") != "" || os.Getenv("CLOUDFLARE_API_TOKEN") != "")
	hasQwenKey := os.Getenv("OTZI_DASHSCOPE_API_KEY") != "" || os.Getenv("DASHSCOPE_API_KEY") != ""
	cfImageModel := strings.TrimSpace(os.Getenv("OTZI_CLOUDFLARE_IMAGE_MODEL"))
	if cfImageModel == "" {
		cfImageModel = "@cf/black-forest-labs/flux-2-klein-4b"
	}
	cfProModel := strings.TrimSpace(os.Getenv("OTZI_CLOUDFLARE_PRO_IMAGE_MODEL"))
	if cfProModel == "" {
		cfProModel = "(same)"
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("[SERVER] =====================================================")
		log.Printf("[SERVER] Ötzi Tattoo Stencil API iniciando")
		log.Printf("[SERVER] Ambiente       : %s", envName)
		log.Printf("[SERVER] Porta          : :%s", port)
		log.Printf("[SERVER] Modo           : %s", modeLabel)
		log.Printf("[SERVER] Provedor IA    : %s", providerName)
		log.Printf("[SERVER] Modelos Gemini : image=%s pro_image=%s vision=%s", imageModel, proImageModel, visionModel)
		if hasCloudflareKey || providerName == "cloudflare" {
			log.Printf("[SERVER] Modelos CF     : image=%s pro_image=%s", cfImageModel, cfProModel)
		}
		log.Printf("[SERVER] Chaves IA      : gemini=%v cloudflare=%v qwen=%v", hasGeminiKey, hasCloudflareKey, hasQwenKey)
		log.Printf("[SERVER] Storage        : %s (jwt_secret_set=%v)", storageInfo, len(jwtSecret) > 0)
		log.Printf("[SERVER] Billing Mode   : %s (ready=%v webhook_secret_set=%v)", billingSvc.Mode(), billingSvc.IsProductionReady(), billingSvc.HasWebhookSecret())
		log.Printf("[SERVER] E-mail (SMTP)  : %s (configured=%v)", mailer.ProviderName(), mailer.IsConfigured())
		log.Printf("[SERVER] AI Global Cap  : %d req/dia (0=ilimitado)", aiGlobalDailyCap)
		log.Printf("[SERVER] CORS           : %s", corsInfo)
		log.Printf("[SERVER] Trusted Proxies: %s", proxiesInfo)
		log.Printf("[SERVER] Job Store      : ttl=%s max_jobs=%d", jobTTL, jobCap)
		log.Printf("[SERVER] Debug Isolate  : %v", os.Getenv("OTZI_DEBUG_ISOLATE") == "1")
		log.Printf("[SERVER] =====================================================")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server failed: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Printf("[SERVER] Sinal de encerramento recebido, finalizando conexões...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("[SERVER] graceful shutdown error: %v", err)
	}
	log.Printf("[SERVER] Servidor encerrado.")
}

func validateProductionConfig(envName string, jwtSecret []byte, databaseURL, allowedOrigins string, billingSvc *billing.Service) error {
	if !strings.EqualFold(strings.TrimSpace(envName), "production") {
		return nil
	}
	if len(jwtSecret) < 32 {
		return fmt.Errorf("OTZI_JWT_SECRET must be at least 32 bytes in production")
	}
	if strings.TrimSpace(allowedOrigins) == "" {
		return fmt.Errorf("ALLOWED_ORIGINS must be configured in production")
	}
	if strings.TrimSpace(databaseURL) == "" {
		return fmt.Errorf("DATABASE_URL must be configured in production")
	}
	if strings.Contains(strings.ToLower(databaseURL), "sslmode=disable") {
		return fmt.Errorf("DATABASE_URL cannot use sslmode=disable in production")
	}
	if billingSvc == nil || !billingSvc.IsLive() || !billingSvc.IsProductionReady() {
		return fmt.Errorf("live billing must be configured in production (mercadopago: OTZI_MP_ACCESS_TOKEN + OTZI_MP_WEBHOOK_SECRET, or revenuecat: OTZI_REVENUECAT_WEBHOOK_AUTH)")
	}
	return nil
}
