'use client';

import { useEffect, useRef, type ReactNode } from 'react';

import { devIntensity, shouldPause } from '@/lib/aurora-motion';

/**
 * Capa de la aurora (BLOG-165): el `div.aurora` que envuelve las manchas que
 * pinta el servidor. En el navegador marca `data-pausa` (el CSS congela las
 * animaciones con `animation-play-state`) mientras la pestaña está oculta o la
 * capa queda fuera de la pantalla, y en desarrollo aplica `?aurora=<intensidad>`
 * como `data-intensidad`. En producción `process.env.NODE_ENV` es
 * 'production' en el bundle y el interruptor no hace nada.
 */
export function AuroraLayer({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const layer = ref.current;
    if (!layer) return;

    const intensity = devIntensity(window.location.search, process.env.NODE_ENV);
    if (intensity) layer.dataset.intensidad = intensity;

    let onScreen = true;
    const update = () => {
      if (shouldPause({ hidden: document.hidden, onScreen })) layer.dataset.pausa = '';
      else delete layer.dataset.pausa;
    };
    document.addEventListener('visibilitychange', update);
    const observer =
      typeof IntersectionObserver === 'undefined'
        ? null
        : new IntersectionObserver((entries) => {
            onScreen = entries.some((entry) => entry.isIntersecting);
            update();
          });
    observer?.observe(layer);
    update();

    return () => {
      document.removeEventListener('visibilitychange', update);
      observer?.disconnect();
    };
  }, []);

  return (
    <div ref={ref} className="aurora" aria-hidden="true">
      {children}
    </div>
  );
}
