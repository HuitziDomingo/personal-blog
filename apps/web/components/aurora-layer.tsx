'use client';

import { useEffect, useRef, type ReactNode } from 'react';

import { devIntensity, shouldPause } from '@/lib/aurora-motion';

/**
 * Capa de la aurora (BLOG-165): el `div.aurora` que envuelve las manchas que
 * pinta el servidor. En el navegador marca `data-pausa` (el CSS congela las
 * animaciones con `animation-play-state`) mientras la pestaña está oculta, y en
 * desarrollo aplica `?aurora=<intensidad>`
 * como `data-intensidad`. En producción `process.env.NODE_ENV` es
 * 'production' en el bundle y el interruptor no hace nada.
 *
 * Sin IntersectionObserver (BLOG-168): la capa es `position: fixed` y cubre
 * siempre la pantalla; vigilar si «sale» de ella solo podía congelarla por
 * error.
 */
export function AuroraLayer({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const layer = ref.current;
    if (!layer) return;

    const intensity = devIntensity(window.location.search, process.env.NODE_ENV);
    if (intensity) layer.dataset.intensidad = intensity;

    const update = () => {
      if (shouldPause({ hidden: document.hidden })) layer.dataset.pausa = '';
      else delete layer.dataset.pausa;
    };
    document.addEventListener('visibilitychange', update);
    update();

    return () => {
      document.removeEventListener('visibilitychange', update);
    };
  }, []);

  return (
    <div ref={ref} className="aurora" aria-hidden="true">
      {children}
    </div>
  );
}
