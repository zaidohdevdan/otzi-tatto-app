export { StencilApiError, hasSessionCookie } from './api/httpClient';
export { DEFAULT_DEMO_PLAN } from './api/planCatalog';
export {
  validateImageForUpload,
  generateStencil,
  reprocessStencil,
  extractTattooWithAI,
  removeBackgroundWithAI,
} from './api/stencilClient';
export {
  registerAccount,
  loginAccount,
  fetchMe,
  logoutAccount,
  requestPasswordReset,
  confirmPasswordReset,
  deleteAccount,
} from './api/authClient';
export {
  type BillingCheckoutSession,
  fetchPlan,
  subscribePlan,
  createBillingCheckout,
  syncBilling,
} from './api/billingClient';
