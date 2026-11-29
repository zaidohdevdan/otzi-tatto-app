import { useCallback, useEffect, useState } from 'react';
import type { LegalDoc } from '@/features/legal/LegalDrawer';

export function useLegalRoutes() {
  const [legalMounted, setLegalMounted] = useState(false);
  const [legalOpen, setLegalOpen] = useState(false);
  const [legalDoc, setLegalDoc] = useState<LegalDoc>('privacy');

  useEffect(() => {
    const syncLegalFromPath = () => {
      const path = window.location.pathname.toLowerCase();
      if (path === '/privacidade') {
        setLegalDoc('privacy');
        setLegalMounted(true);
        setLegalOpen(true);
      } else if (path === '/termos') {
        setLegalDoc('terms');
        setLegalMounted(true);
        setLegalOpen(true);
      }
    };
    syncLegalFromPath();
    window.addEventListener('popstate', syncLegalFromPath);
    return () => window.removeEventListener('popstate', syncLegalFromPath);
  }, []);

  const openLegal = useCallback((doc: LegalDoc) => {
    setLegalMounted(true);
    setLegalDoc(doc);
    setLegalOpen(true);
  }, []);

  const handleLegalOpenChange = useCallback((open: boolean) => {
    setLegalOpen(open);
    if (!open) {
      const path = window.location.pathname.toLowerCase();
      if (path === '/privacidade' || path === '/termos') {
        window.history.replaceState({}, '', '/');
      }
    }
  }, []);

  return {
    legalMounted,
    legalOpen,
    legalDoc,
    setLegalDoc,
    openLegal,
    handleLegalOpenChange,
  };
}
