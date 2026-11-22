import React, { useCallback, useEffect, useState } from 'react';
import { ActivityIndicator, Pressable, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import {
  AlertTriangle,
  ArrowLeft,
  Bluetooth,
  CheckCircle2,
  Printer,
  RefreshCw,
} from 'lucide-react-native';
import { Badge, Button, Card, Text } from '@/components/ui';
import { BluetoothPrinter, PrintState, StencilResult } from '@/lib/types';
import { cn } from '@/lib/utils';
import {
  getLastUsedPrinter,
  listPairedPrinters,
  PrintAdapterError,
  printStencilRaster,
} from './printAdapter';

export interface PrintScreenProps {
  stencil: StencilResult;
  onBackToPreview: () => void;
  onDone: () => void;
}

export function PrintScreen({
  stencil,
  onBackToPreview,
  onDone,
}: PrintScreenProps) {
  const [printers, setPrinters] = useState<BluetoothPrinter[]>([]);
  const [selectedPrinter, setSelectedPrinter] =
    useState<BluetoothPrinter | null>(getLastUsedPrinter());
  const [loadingPrinters, setLoadingPrinters] = useState(true);
  const [printState, setPrintState] = useState<PrintState>({ status: 'idle' });

  const loadPrinters = useCallback(async () => {
    setLoadingPrinters(true);
    setPrintState({ status: 'idle' });
    try {
      const devices = await listPairedPrinters();
      setPrinters(devices);
      const preferred = devices.find((d) => d.lastUsed) ?? devices[0] ?? null;
      if (preferred) {
        setSelectedPrinter(preferred);
      }
    } catch (err: unknown) {
      if (err instanceof PrintAdapterError) {
        setPrintState({
          status: 'error',
          code: err.code,
          message: err.message,
        });
      } else {
        setPrintState({
          status: 'error',
          code: 'UNKNOWN',
          message: 'Erro ao buscar impressoras Bluetooth.',
        });
      }
    } finally {
      setLoadingPrinters(false);
    }
  }, []);

  useEffect(() => {
    void loadPrinters();
  }, [loadPrinters]);

  const handlePrint = async () => {
    if (!selectedPrinter) {
      return;
    }

    setPrintState({
      status: 'connecting',
      printerName: selectedPrinter.name,
    });

    try {
      await printStencilRaster(
        selectedPrinter,
        stencil.previewUri,
        stencil.widthPx,
        (progress) => {
          setPrintState({
            status: 'printing',
            progress,
            printerName: selectedPrinter.name,
          });
        }
      );
      setPrintState({
        status: 'success',
        printerName: selectedPrinter.name,
      });
    } catch (err: unknown) {
      if (err instanceof PrintAdapterError) {
        setPrintState({
          status: 'error',
          code: err.code,
          message: err.message,
        });
      } else {
        setPrintState({
          status: 'error',
          code: 'PRINT_INTERRUPTED',
          message: 'Falha ao imprimir. Tente novamente.',
        });
      }
    }
  };

  const isBusy =
    printState.status === 'connecting' || printState.status === 'printing';

  return (
    <SafeAreaView className="flex-1 bg-zinc-950 px-5 pb-6 pt-4">
      {/* Header */}
      <View className="flex-row items-center justify-between">
        <Text variant="display" className="text-4xl leading-none">
          IMPRESSÃO
        </Text>
        <Badge
          label={`${stencil.widthPx} px ESC/POS`}
          icon={<Bluetooth size={14} color="#a1a1aa" />}
        />
      </View>

      {/* Main Content */}
      <View className="flex-1 justify-center py-6">
        {printState.status === 'success' ? (
          <Card className="items-center gap-3 border-emerald-700/50 bg-emerald-950/30 p-6">
            <CheckCircle2 size={44} color="#34d399" />
            <Text variant="title" className="text-center">
              Decalque impresso
            </Text>
            <Text variant="muted" className="text-center">
              Enviado para {printState.printerName}.
            </Text>
          </Card>
        ) : printState.status === 'error' ? (
          <Card className="items-center gap-3 border-red-700/60 bg-red-950/40 p-6">
            <AlertTriangle size={40} color="#f87171" />
            <Text variant="title" className="text-center">
              Falha na impressão
            </Text>
            <Text className="text-center font-sans text-sm text-red-200">
              {printState.message}
            </Text>
          </Card>
        ) : isBusy ? (
          <Card className="items-center gap-4 p-6">
            <ActivityIndicator size="large" color="#ea580c" />
            <Text variant="title" className="text-center">
              {printState.status === 'connecting'
                ? 'Conectando à impressora…'
                : `Imprimindo decalque (${printState.progress}%)…`}
            </Text>
            <Text variant="muted">{printState.printerName}</Text>
          </Card>
        ) : (
          <Card className="gap-3 p-4">
            <View className="flex-row items-center justify-between">
              <Text className="font-sans-semibold text-sm text-white">
                Impressoras pareadas
              </Text>
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Atualizar lista de impressoras"
                onPress={loadPrinters}
                className="min-h-[40px] flex-row items-center gap-1.5 px-2 active:opacity-80"
              >
                <RefreshCw size={15} color="#a1a1aa" />
                <Text variant="caption">Atualizar</Text>
              </Pressable>
            </View>

            {loadingPrinters ? (
              <View className="items-center py-6">
                <ActivityIndicator size="small" color="#ea580c" />
                <Text variant="muted" className="mt-2">
                  Buscando impressoras…
                </Text>
              </View>
            ) : printers.length === 0 ? (
              <Text variant="muted" className="py-4 text-center">
                Nenhuma impressora pareada encontrada. Pareie sua térmica nas
                configurações do Bluetooth.
              </Text>
            ) : (
              <View className="gap-2">
                {printers.map((printer) => {
                  const selected = selectedPrinter?.id === printer.id;
                  return (
                    <Pressable
                      key={printer.id}
                      accessibilityRole="radio"
                      accessibilityLabel={`Selecionar impressora ${printer.name}`}
                      accessibilityState={{ selected }}
                      onPress={() => setSelectedPrinter(printer)}
                      className={cn(
                        'min-h-[52px] flex-row items-center justify-between rounded-lg border px-4 py-3 active:opacity-80',
                        selected
                          ? 'border-orange-600 bg-orange-600/15'
                          : 'border-zinc-800 bg-zinc-950'
                      )}
                    >
                      <View>
                        <Text className="font-sans-semibold text-sm text-white">
                          {printer.name}
                        </Text>
                        <Text variant="caption">{printer.address}</Text>
                      </View>
                      {printer.lastUsed ? (
                        <Badge label="Última usada" variant="neutral" />
                      ) : null}
                    </Pressable>
                  );
                })}
              </View>
            )}
          </Card>
        )}
      </View>

      {/* Bottom Actions */}
      <View className="gap-3">
        {printState.status === 'success' ? (
          <>
            <Button
              label="Nova arte"
              variant="primary"
              onPress={onDone}
              accessibilityLabel="Voltar para a tela inicial e capturar nova arte"
            />
            <Button
              label="Reimprimir"
              variant="outline"
              onPress={handlePrint}
              icon={<Printer size={18} color="#ffffff" />}
              accessibilityLabel="Reimprimir o mesmo decalque"
            />
          </>
        ) : (
          <>
            <Button
              label={
                printState.status === 'error'
                  ? 'Tentar novamente'
                  : 'Imprimir agora'
              }
              variant="primary"
              loading={isBusy}
              disabled={!selectedPrinter || loadingPrinters}
              onPress={handlePrint}
              icon={<Printer size={18} color="#ffffff" />}
              accessibilityLabel="Enviar decalque para impressora térmica"
            />
            <Button
              label="Voltar ao preview"
              variant="outline"
              disabled={isBusy}
              onPress={onBackToPreview}
              icon={<ArrowLeft size={18} color="#ffffff" />}
              accessibilityLabel="Voltar para o preview do decalque"
            />
          </>
        )}
      </View>
    </SafeAreaView>
  );
}
