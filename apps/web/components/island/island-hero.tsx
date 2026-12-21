'use client';

import { Box, Spinner } from '@chakra-ui/react';
import dynamic from 'next/dynamic';
import Image, { getImageProps } from 'next/image';
import { useEffect, useRef, useState } from 'react';

import poster from '@/assets/img/isla.webp';

import type { IslandControlsText } from './island-scene';
import { browserLoadingEnv, islandMode, REDUCED_MOTION_QUERY, supportsWebGL, whenIdleAndVisible } from './island-loading';

// three.js va solo en este chunk: se pide cuando el componente se monta, no
// en el JS inicial de la portada, y nunca en el servidor.
const IslandScene = dynamic(() => import('./island-scene'), { ssr: false });

/**
 * `waiting`: el spinner, hasta que el navegador quede libre y la isla esté en
 * pantalla. `loading`: el spinner, mientras la escena carga, todavía invisible.
 * `ready`: la escena, sin spinner. `static`: la imagen fija, para siempre
 * (reduced-motion, sin WebGL o si la escena falla).
 */
export type IslandPhase = 'waiting' | 'loading' | 'ready' | 'static';

/** Proporción del hueco: la de la imagen fija, para que nada se mueva (CLS 0). */
const ASPECT_RATIO = `${String(poster.width)} / ${String(poster.height)}`;
/** Ancho máximo de la isla en la portada (la columna de la portada). */
export const HERO_MAX_WIDTH = 720;
/** Margen lateral de la página (`main`): 1rem por lado. */
const PAGE_GUTTER_PX = 32;

/**
 * `sizes` de la imagen fija: `maxWidth` px cuando la ventana deja sitio para
 * ella y su margen; antes, el ancho de la ventana menos el margen.
 */
export function islandSizes(maxWidth: number): string {
  return `(min-width: ${String(maxWidth + PAGE_GUTTER_PX)}px) ${String(maxWidth)}px, calc(100vw - 2rem)`;
}

/**
 * Cómo pide el navegador la imagen fija. En la portada (`priority`) es el LCP
 * con reduced-motion: prioridad alta, sin lazy. En las demás páginas es un
 * adorno: `loading="lazy"` y sin `fetchPriority`, para no competir con el LCP
 * ni descargarse fuera de pantalla.
 */
export function posterLoading(priority: boolean): { fetchPriority?: 'high'; loading?: 'lazy' } {
  return priority ? { fetchPriority: 'high' } : { loading: 'lazy' };
}
/** Media query de las ventanas más angostas que `px` (sin solaparse con `min-width: px`). */
export function belowQuery(px: number): string {
  return `(max-width: ${String(px - 0.02)}px)`;
}

/** GIF transparente de 1 px: lo que pide `<picture>` cuando no hay reduced-motion (no descarga nada). */
const BLANK = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7';
/** Visualmente oculto, pero en el árbol de accesibilidad (como `sr-only`). */
const VISUALLY_HIDDEN = {
  position: 'absolute',
  width: '1px',
  height: '1px',
  overflow: 'hidden',
  clip: 'rect(0, 0, 0, 0)',
  whiteSpace: 'nowrap',
} as const;

/**
 * La imagen fija mientras no se sabe si habrá escena (el HTML del servidor no
 * sabe si hay reduced-motion). Con reduced-motion se ve desde el primer
 * pintado; sin él, `<picture>` elige un GIF vacío (la imagen ni se descarga) y
 * queda oculta a la vista, pero su alt sigue describiendo la isla.
 */
function MotionAwarePoster({
  alt,
  sizes,
  priority,
  staticBelow,
}: {
  alt: string;
  sizes: string;
  priority: boolean;
  staticBelow?: number | undefined;
}) {
  const { props } = getImageProps({ src: poster, alt, sizes, ...posterLoading(priority) });
  // Donde la isla siempre es fija (`staticBelow`), la imagen se ve desde el
  // primer pintado: su `<source>` va antes que el GIF vacío y no se oculta.
  const hidden = staticBelow
    ? { [`@media (prefers-reduced-motion: no-preference) and (min-width: ${String(staticBelow)}px)`]: VISUALLY_HIDDEN }
    : undefined;
  return (
    <Box asChild {...(hidden ? { css: hidden } : { _motionSafe: VISUALLY_HIDDEN })}>
      <picture>
        {staticBelow && <source media={belowQuery(staticBelow)} srcSet={props.srcSet} sizes={props.sizes} />}
        <source media="(prefers-reduced-motion: no-preference)" srcSet={BLANK} />
        <img {...props} alt={alt} style={{ width: '100%', height: 'auto' }} />
      </picture>
    </Box>
  );
}

export interface IslandHeroText extends IslandControlsText {
  /** Texto del spinner para lectores de pantalla. */
  loading: string;
}

export interface IslandHeroProps {
  alt: string;
  controls: IslandHeroText;
  /** Ancho máximo en px; el hueco mantiene la proporción de la imagen fija. */
  maxWidth?: number;
  /**
   * Si la imagen fija es el LCP de la página (la portada). Fuera de la
   * portada va en `false`: carga diferida y sin prioridad alta.
   */
  priority?: boolean;
  /**
   * `sizes` de la imagen fija, cuando el hueco cambia de ancho con la
   * ventana (el hero compacto, BLOG-245). Sin él, `islandSizes(maxWidth)`.
   */
  sizes?: string;
  /**
   * Ancho de ventana en px por debajo del cual la isla es siempre la imagen
   * fija, sin three.js (BLOG-246: el hero compacto en móvil, donde mide 120 px).
   */
  staticBelow?: number;
}

/**
 * La isla 3D: la de la portada (BLOG-107) y, compacta y sin prioridad, la del
 * hero de la 404, el CV y los trabajos (BLOG-245).
 */
export function IslandHero({
  alt,
  controls,
  maxWidth = HERO_MAX_WIDTH,
  priority = true,
  sizes: sizesProp,
  staticBelow,
}: IslandHeroProps) {
  const sizes = sizesProp ?? islandSizes(maxWidth);
  const loading = posterLoading(priority);
  const ref = useRef<HTMLDivElement>(null);
  const [phase, setPhase] = useState<IslandPhase>('waiting');

  useEffect(() => {
    const element = ref.current;
    if (!element) {
      return;
    }
    const reducedMotion = window.matchMedia(REDUCED_MOTION_QUERY);
    const alwaysStatic = staticBelow !== undefined && window.matchMedia(belowQuery(staticBelow)).matches;
    if (
      alwaysStatic ||
      islandMode({ reducedMotion: reducedMotion.matches, webgl: supportsWebGL(document) }) === 'static'
    ) {
      setPhase('static');
      return;
    }

    // Si el sistema activa reduced-motion con la isla ya cargada, se desmonta
    // la escena (que libera sus recursos) y vuelve la imagen.
    const onMotionChange = (event: MediaQueryListEvent) => {
      if (event.matches) {
        setPhase('static');
      }
    };
    reducedMotion.addEventListener('change', onMotionChange);
    const cancel = whenIdleAndVisible(
      element,
      () => {
        setPhase((current) => (current === 'waiting' ? 'loading' : current));
      },
      browserLoadingEnv(window),
    );

    return () => {
      cancel();
      reducedMotion.removeEventListener('change', onMotionChange);
    };
  }, [staticBelow]);

  const showScene = phase === 'loading' || phase === 'ready';

  return (
    <Box
      ref={ref}
      position="relative"
      w="full"
      maxW={`${String(maxWidth)}px`}
      mx="auto"
      aspectRatio={ASPECT_RATIO}
      data-island-phase={phase}
    >
      {phase === 'static' ? (
        <Image src={poster} alt={alt} sizes={sizes} {...loading} style={{ width: '100%', height: 'auto' }} />
      ) : (
        <MotionAwarePoster alt={alt} sizes={sizes} priority={priority} staticBelow={staticBelow} />
      )}
      {(phase === 'waiting' || phase === 'loading') && (
        // Como el spinner del perro: centrado en el hueco mientras carga el
        // modelo. Con reduced-motion no se ve ni gira (ahí manda la imagen).
        <Box
          role="status"
          position="absolute"
          inset="0"
          display="flex"
          alignItems="center"
          justifyContent="center"
          _motionReduce={{ display: 'none' }}
          {...(staticBelow ? { css: { [`@media ${belowQuery(staticBelow)}`]: { display: 'none' } } } : {})}
          data-island-spinner=""
        >
          <Spinner
            size="xl"
            borderWidth="3px"
            color="brand.accent"
            css={{ '--spinner-track-color': 'colors.border' }}
            _motionReduce={{ animation: 'none' }}
          />
          <span className="sr-only">{controls.loading}</span>
        </Box>
      )}
      {phase !== 'static' && (
        // Sin JavaScript no hay escena: la imagen fija, encima del spinner.
        <noscript>
          <style>{'[data-island-spinner]{display:none}'}</style>
          <img
            src={poster.src}
            alt={alt}
            width={poster.width}
            height={poster.height}
            {...(priority ? {} : { loading: 'lazy' as const })}
            style={{ position: 'absolute', inset: 0, width: '100%', height: 'auto' }}
          />
        </noscript>
      )}
      {showScene && (
        <IslandScene
          text={controls}
          visible={phase === 'ready'}
          onReady={() => {
            setPhase((current) => (current === 'loading' ? 'ready' : current));
          }}
          onError={() => {
            setPhase('static');
          }}
        />
      )}
    </Box>
  );
}
