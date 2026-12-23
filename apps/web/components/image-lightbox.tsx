'use client';

import { Box, chakra } from '@chakra-ui/react';
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent as ReactMouseEvent, type PointerEvent, type SyntheticEvent } from 'react';

import { LIGHTBOX_ATTR, lightboxImageOf, type LightboxImage } from '@/lib/lightbox';
import { clampView, distance, midpoint, RESTING_VIEW, swipeOf, TAP_SCALE, zoomAt, type Point, type View } from '@/lib/pinch-zoom';

import { ChevronLeftIcon, ChevronRightIcon, CloseIcon } from './icons';

const DOUBLE_TAP_MS = 300;
/** Px que se puede mover un toque y seguir siendo un toque. */
const TAP_SLOP_PX = 8;
/** Alto de la imagen: la pantalla menos la barra de arriba y el pie. */
const IMAGE_MAX_HEIGHT = 'calc(100dvh - 9.5rem)';

/** En móvil, a los lados del pie, donde llega el pulgar y no tapan la imagen. */
const ARROW_POSITION = { top: { base: 'auto', md: 'calc(50% - 1.375rem)' }, bottom: { base: '4', md: 'auto' } };

interface Opened {
  images: LightboxImage[];
  index: number;
  opener: HTMLElement;
}

/**
 * Lightbox de las imágenes de un post (BLOG-254). Los botones ya vienen del
 * servidor (lib/markdown.ts y post-cover.tsx); aquí se escucha su clic, que el
 * navegador también dispara con Enter y Espacio. No pinta nada ni pide la
 * imagen grande hasta abrirse.
 */
export function ImageLightbox() {
  const [opened, setOpened] = useState<Opened | null>(null);

  useEffect(() => {
    const onClick = (event: MouseEvent) => {
      const opener = event.target instanceof Element ? event.target.closest<HTMLElement>(`button[${LIGHTBOX_ATTR}]`) : null;
      if (opener === null || event.defaultPrevented) {
        return;
      }

      const buttons = [...document.querySelectorAll(`button[${LIGHTBOX_ATTR}]`)].filter((button) => button.querySelector('img') !== null);
      const images = buttons.map(lightboxImageOf).filter((image) => image !== null);
      const index = buttons.indexOf(opener);
      if (index !== -1) {
        setOpened({ images, index, opener });
      }
    };
    document.addEventListener('click', onClick);

    return () => {
      document.removeEventListener('click', onClick);
    };
  }, []);

  const close = useCallback(() => {
    setOpened(null);
  }, []);

  return opened && <LightboxDialog {...opened} onClose={close} />;
}

function LightboxDialog({ images, index: initial, opener, onClose }: Opened & { onClose: () => void }) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const [index, setIndex] = useState(initial);
  const image = images[index];
  const many = images.length > 1;

  // Modal nativo: lo de detrás queda inerte. Al desmontar, el foco vuelve al
  // botón de la imagen; Safari no enfoca un botón al hacer clic, así que el
  // navegador no siempre lo devuelve solo.
  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    const root = document.documentElement;
    const { overflow, scrollbarGutter } = root.style;
    // Sin scroll detrás; si la barra ocupa sitio, se conserva para no mover la página.
    if (window.innerWidth > root.clientWidth) {
      root.style.scrollbarGutter = 'stable';
    }
    root.style.overflow = 'hidden';
    dialog?.showModal();
    closeRef.current?.focus();

    return () => {
      dialog?.close();
      root.style.overflow = overflow;
      root.style.scrollbarGutter = scrollbarGutter;
      opener.focus({ preventScroll: true });
    };
  }, [opener]);

  const move = useCallback(
    (step: number) => {
      setIndex((current) => (current + step + images.length) % images.length);
    },
    [images.length],
  );

  const onKeyDown = (event: KeyboardEvent<HTMLDialogElement>) => {
    if (event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    if (event.key === 'Escape') {
      event.preventDefault();
      onClose();
    } else if (many && (event.key === 'ArrowLeft' || event.key === 'ArrowRight')) {
      event.preventDefault();
      move(event.key === 'ArrowLeft' ? -1 : 1);
    } else if (event.key === 'Tab') {
      // El modal nativo deja salir el foco a la barra del navegador: aquí da la vuelta.
      const buttons = [...event.currentTarget.querySelectorAll('button')];
      const edge = event.shiftKey ? buttons[0] : buttons.at(-1);
      if (document.activeElement === edge) {
        event.preventDefault();
        (event.shiftKey ? buttons.at(-1) : buttons[0])?.focus();
      }
    }
  };

  if (!image) {
    return null;
  }

  return (
    <chakra.dialog
      ref={dialogRef}
      aria-label="Imagen ampliada"
      onKeyDown={onKeyDown}
      // Esc y el gesto «atrás» de Android.
      onCancel={(event: SyntheticEvent) => {
        event.preventDefault();
        onClose();
      }}
      position="fixed"
      inset="0"
      width="100dvw"
      height="100dvh"
      maxWidth="none"
      maxHeight="none"
      margin="0"
      padding="0"
      border="0"
      overflow="hidden"
      color="white"
      bg="transparent"
      animation="fade-in 0.18s ease-out"
      css={{
        '&::backdrop': { background: 'rgb(0 0 0 / 0.8)', backdropFilter: 'blur(14px)', animation: 'fade-in 0.18s ease-out' },
        '@media (prefers-reduced-motion: reduce)': { animation: 'none', '&::backdrop': { animation: 'none' } },
        '@media (prefers-reduced-transparency: reduce)': { '&::backdrop': { background: 'black', backdropFilter: 'none' } },
      }}
    >
      <Stage key={index} image={image} many={many} onClose={onClose} onMove={move} />
      {many && (
        <Box position="absolute" top="4" left="4" lineHeight="2.75rem" fontSize="sm" aria-live="polite" pointerEvents="none">
          <chakra.span srOnly>Imagen </chakra.span>
          {index + 1} de {images.length}
        </Box>
      )}
      <RoundButton ref={closeRef} label="Cerrar" onClick={onClose} top="4" right="4">
        <CloseIcon />
      </RoundButton>
      {many && (
        <>
          <RoundButton
            label="Imagen anterior"
            onClick={() => {
              move(-1);
            }}
            left={{ base: '2', md: '4' }}
            {...ARROW_POSITION}
          >
            <ChevronLeftIcon />
          </RoundButton>
          <RoundButton
            label="Imagen siguiente"
            onClick={() => {
              move(1);
            }}
            right={{ base: '2', md: '4' }}
            {...ARROW_POSITION}
          >
            <ChevronRightIcon />
          </RoundButton>
        </>
      )}
    </chakra.dialog>
  );
}

const Round = chakra('button', {
  base: {
    position: 'absolute',
    display: 'grid',
    placeItems: 'center',
    width: '2.75rem',
    height: '2.75rem',
    borderRadius: 'full',
    fontSize: '1.375rem',
    color: 'white',
    bg: 'rgb(0 0 0 / 0.6)',
    borderWidth: '1px',
    borderColor: 'rgb(255 255 255 / 0.35)',
    cursor: 'pointer',
    _hover: { bg: 'rgb(60 60 60 / 0.9)' },
    _focusVisible: { outline: '3px solid white', outlineOffset: '2px' },
  },
});

function RoundButton({ label, ...props }: { label: string } & React.ComponentProps<typeof Round>) {
  return <Round type="button" aria-label={label} {...props} />;
}

interface Gesture {
  pointers: Map<number, Point>;
  start: Point;
  moved: boolean;
  /** Hubo dos dedos: al soltar el último no cuenta como arrastre ni toque. */
  pinched: boolean;
}

/**
 * La imagen y su pie, con los gestos: pellizcar y doble toque para el zoom,
 * arrastrar para moverla ampliada y, sin zoom, deslizar a los lados para
 * cambiar de imagen o en vertical para cerrar. El zoom es de la imagen y no de
 * la página, así que «Cerrar» no se sale de la pantalla.
 */
function Stage({ image, many, onClose, onMove }: { image: LightboxImage; many: boolean; onClose: () => void; onMove: (step: number) => void }) {
  const imageRef = useRef<HTMLImageElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const gesture = useRef<Gesture>({ pointers: new Map(), start: { x: 0, y: 0 }, moved: false, pinched: false });
  const lastTap = useRef<{ time: number; at: Point } | null>(null);
  const [view, setView] = useState<View>(RESTING_VIEW);
  const [size, setSize] = useState(image.size);
  const [loaded, setLoaded] = useState(false);

  const fromCenter = (point: Point): Point => {
    const box = stageRef.current?.getBoundingClientRect();

    return box ? { x: point.x - box.left - box.width / 2, y: point.y - box.top - box.height / 2 } : point;
  };
  const limit = (next: View): View => {
    const img = imageRef.current;
    const stage = stageRef.current;

    return img && stage
      ? clampView(next, { width: img.offsetWidth, height: img.offsetHeight }, { width: stage.clientWidth, height: stage.clientHeight })
      : next;
  };

  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) {
      return;
    }
    const current = gesture.current;
    const point = { x: event.clientX, y: event.clientY };
    if (current.pointers.size === 0) {
      current.start = point;
      current.moved = false;
      current.pinched = false;
    }
    current.pointers.set(event.pointerId, point);
    if (current.pointers.size > 1) {
      current.pinched = true;
    }
  };

  const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const current = gesture.current;
    const before = current.pointers.get(event.pointerId);
    if (!before) {
      return;
    }
    const point = { x: event.clientX, y: event.clientY };
    if (!current.moved && distance(current.start, point) > TAP_SLOP_PX) {
      current.moved = true;
      // Al mover, no antes: capturarlo ya cambiaría el destino del clic.
      event.currentTarget.setPointerCapture(event.pointerId);
    }

    const other = [...current.pointers].find(([id]) => id !== event.pointerId)?.[1];
    if (other) {
      const spread = distance(before, other);
      if (spread > 0) {
        const from = fromCenter(midpoint(before, other));
        const to = fromCenter(midpoint(point, other));
        const factor = distance(point, other) / spread;
        setView((v) => limit(zoomAt(v, v.scale * factor, from, to)));
      }
    } else {
      setView((v) => (v.scale > 1 ? limit({ ...v, x: v.x + point.x - before.x, y: v.y + point.y - before.y }) : v));
    }
    current.pointers.set(event.pointerId, point);
  };

  const onPointerUp = (event: PointerEvent<HTMLDivElement>) => {
    const current = gesture.current;
    if (!current.pointers.delete(event.pointerId) || current.pointers.size > 0 || current.pinched) {
      return;
    }

    const point = { x: event.clientX, y: event.clientY };
    if (current.moved) {
      const swipe = event.pointerType !== 'mouse' && view.scale === 1 ? swipeOf(point.x - current.start.x, point.y - current.start.y) : null;
      if (swipe === 'close') {
        onClose();
      } else if (swipe && many) {
        onMove(swipe === 'next' ? 1 : -1);
      }
      return;
    }

    if (event.target !== imageRef.current) {
      return;
    }
    const tap = lastTap.current;
    if (tap && event.timeStamp - tap.time < DOUBLE_TAP_MS && distance(tap.at, point) < TAP_SLOP_PX * 4) {
      lastTap.current = null;
      setView((v) => (v.scale > 1 ? RESTING_VIEW : limit(zoomAt(v, TAP_SCALE, fromCenter(point)))));
    } else {
      lastTap.current = { time: event.timeStamp, at: point };
    }
  };

  // Clic fuera de la imagen y del pie. Un arrastre que termina ahí no cuenta.
  const onClick = (event: ReactMouseEvent<HTMLElement>) => {
    if (event.target === event.currentTarget && !gesture.current.moved && !gesture.current.pinched) {
      onClose();
    }
  };

  const ratio = size ? size.width / size.height : null;
  const caption = [image.alt.trim(), image.note ?? ''].filter((text) => text !== '');

  return (
    <chakra.figure display="flex" flexDirection="column" width="100%" height="100%" margin="0" paddingTop="4.5rem" onClick={onClick}>
      <Box
        ref={stageRef}
        flex="1"
        minHeight="0"
        display="grid"
        placeItems="center"
        paddingInline={{ base: '2', md: '20' }}
        // Los dedos son para la imagen, no para el zoom ni el scroll de la página.
        touchAction="none"
        userSelect="none"
        onClick={onClick}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={(event) => {
          gesture.current.pointers.delete(event.pointerId);
          gesture.current.moved = true;
        }}
      >
        {/* next/image no: la versión grande de la portada ya viene como srcset y
            las del contenido no pasan por su optimizador. */}
        <img
          ref={imageRef}
          src={image.src}
          {...(image.srcSet ? { srcSet: image.srcSet, sizes: '100vw' } : {})}
          alt={image.alt}
          draggable={false}
          onLoad={(event) => {
            const { naturalWidth, naturalHeight } = event.currentTarget;
            setLoaded(true);
            if (size === null && naturalWidth > 0 && naturalHeight > 0) {
              setSize({ width: naturalWidth, height: naturalHeight });
            }
          }}
          style={{
            display: 'block',
            maxWidth: '100%',
            maxHeight: IMAGE_MAX_HEIGHT,
            borderRadius: '0.5rem',
            transform: `translate(${String(view.x)}px, ${String(view.y)}px) scale(${String(view.scale)})`,
            ...(ratio
              ? {
                  aspectRatio: String(ratio),
                  height: 'auto',
                  width: `min(100%, calc((100dvh - 9.5rem) * ${String(ratio)})${image.maxWidth ? `, ${String(image.maxWidth)}px` : ''})`,
                }
              : {}),
            ...(image.thumbnail && !loaded ? { background: `url("${image.thumbnail}") center / 100% 100% no-repeat` } : {}),
          }}
        />
      </Box>
      <chakra.figcaption
        minHeight="5rem"
        maxHeight="5rem"
        overflowY="auto"
        paddingBlock="3"
        paddingInline={many ? { base: '16', md: '4' } : '4'}
        maxWidth="70ch"
        marginInline="auto"
        textAlign="center"
        fontSize="sm"
        lineHeight="1.5"
      >
        {caption.map((text) => (
          <chakra.span key={text} display="block">
            {text}
          </chakra.span>
        ))}
      </chakra.figcaption>
    </chakra.figure>
  );
}
