import type { SVGProps } from 'react';

/**
 * Logo de la marca (BLOG-164): el escudo con el león y la estrella del norte
 * de `assets/img/escudo.svg`, inline para que llegue con el HTML. Es
 * decorativo: quien lo usa nombra el link con su propio texto o aria-label.
 * `brand-shield.test.tsx` comprueba que las formas son las del archivo.
 */
export function BrandShield(props: SVGProps<SVGSVGElement>) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" aria-hidden="true" focusable="false" {...props}>
      <path d="M8 4 H56 V30 C56 46 45 55 32 61 C19 55 8 46 8 30 Z" fill="#14233f" stroke="#e9b24c" strokeWidth="2.5" />
      <polygon
        fill="#e9b24c"
        points="32.0,12.0 35.9,18.6 42.8,15.2 42.6,22.8 50.2,23.7 45.9,30.0 51.8,34.8 44.7,37.8 47.1,45.1 39.6,43.8 37.6,51.2 32.0,46.0 26.4,51.2 24.4,43.8 16.9,45.1 19.3,37.8 12.2,34.8 18.1,30.0 13.8,23.7 21.4,22.8 21.2,15.2 28.1,18.6"
      />
      <polygon fill="#f3d6a2" points="23,22 41,22 44,31 39,41 32,45 25,41 20,31" />
      <polygon fill="#14233f" points="24,29.5 30,30.5 29.3,32.5 24.8,31.5" />
      <polygon fill="#14233f" points="40,29.5 34,30.5 34.7,32.5 39.2,31.5" />
      <polygon fill="#14233f" points="29,35 35,35 32,38.5" stroke="#14233f" strokeWidth="1" strokeLinejoin="round" />
      <path
        d="M32 38.5 V40.5 M32 40.5 L29.5 42.3 M32 40.5 L34.5 42.3"
        stroke="#14233f"
        strokeWidth="1.3"
        strokeLinecap="round"
        fill="none"
      />
      <polygon fill="#e9b24c" points="48.0,6.5 49.0,10.0 52.5,11.0 49.0,12.0 48.0,15.5 47.0,12.0 43.5,11.0 47.0,10.0" />
    </svg>
  );
}
