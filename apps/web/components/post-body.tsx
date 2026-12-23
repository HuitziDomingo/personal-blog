import { Box } from '@chakra-ui/react';

/**
 * Tipografía de lectura para el HTML de un post, ya sanitizado en el servidor
 * con packages/markdown (ADR-017, punto 5). Los estilos van por selector
 * porque el HTML no lleva clases: la allowlist no permite `class`. La única
 * excepción es la fachada de los videos de YouTube (`.youtube-embed`), que
 * escribe el propio paquete después de sanitizar (ADR-042, punto 16). Los
 * bloques de código ya vienen resaltados desde el servidor (lib/highlight.ts).
 */
export function PostBody({ html }: { html: string }) {
  return (
    <Box
      fontSize={{ base: '1.0625rem', md: '1.125rem' }}
      lineHeight="1.8"
      css={{
        overflowWrap: 'break-word',
        '& > * + *': { marginTop: '1.25em' },
        '& h1, & h2, & h3, & h4, & h5, & h6': {
          fontFamily: 'heading',
          fontWeight: '800',
          lineHeight: '1.3',
          marginTop: '2em',
          scrollMarginTop: '5rem',
        },
        '& h1': { fontSize: '1.875em' },
        '& h2': { fontSize: '1.5em' },
        '& h3': { fontSize: '1.25em' },
        '& h4, & h5, & h6': { fontSize: '1.05em' },
        '& h2 + *, & h3 + *, & h4 + *': { marginTop: '0.75em' },
        '& a': {
          color: 'brand.link',
          textDecoration: 'underline',
          textUnderlineOffset: '3px',
          textDecorationThickness: '1px',
          _hover: { textDecorationThickness: '2px' },
        },
        '& strong': { fontWeight: '700' },
        '& ul, & ol': { paddingInlineStart: '1.5em' },
        '& ul': { listStyleType: 'disc' },
        '& ol': { listStyleType: 'decimal' },
        '& li + li': { marginTop: '0.4em' },
        '& li::marker': { color: 'brand.accent' },
        '& blockquote': {
          borderInlineStartWidth: '4px',
          borderColor: 'brand.accent',
          bg: 'brand.surface',
          borderRadius: '0 0.5rem 0.5rem 0',
          paddingBlock: '0.75em',
          paddingInline: '1.25em',
          color: 'fg.muted',
          fontStyle: 'italic',
        },
        '& blockquote > * + *': { marginTop: '0.75em' },
        '& code': {
          fontFamily: 'mono',
          fontSize: '0.875em',
          bg: 'brand.code',
          borderRadius: 'sm',
          paddingInline: '0.35em',
          paddingBlock: '0.1em',
        },
        '& pre': {
          bg: 'brand.code',
          borderWidth: '1px',
          borderRadius: 'lg',
          padding: '1em 1.25em',
          overflowX: 'auto',
          fontSize: '0.875em',
          lineHeight: '1.65',
          tabSize: '2',
        },
        '& pre code': { bg: 'transparent', padding: '0', fontSize: 'inherit', borderRadius: '0' },
        // Tokens de Shiki (lib/highlight.ts): cada uno trae sus colores claro y
        // oscuro como variables en su `style`; aquí se elige según el modo.
        '& pre code span': {
          color: 'var(--shiki-light)',
          fontStyle: 'var(--shiki-light-font-style)',
          fontWeight: 'var(--shiki-light-font-weight)',
          textDecoration: 'var(--shiki-light-text-decoration)',
          _dark: {
            color: 'var(--shiki-dark)',
            fontStyle: 'var(--shiki-dark-font-style)',
            fontWeight: 'var(--shiki-dark-font-weight)',
            textDecoration: 'var(--shiki-dark-text-decoration)',
          },
        },
        '& img': {
          display: 'block',
          maxWidth: '100%',
          height: 'auto',
          marginInline: 'auto',
          borderRadius: 'lg',
          borderWidth: '1px',
        },
        // El botón del lightbox (lib/markdown.ts) no cambia el sitio de la imagen.
        '& button[data-lightbox]': {
          display: 'block',
          width: 'fit-content',
          maxWidth: '100%',
          marginInline: 'auto',
          padding: '0',
          border: '0',
          bg: 'transparent',
          borderRadius: 'lg',
          cursor: 'zoom-in',
          _focusVisible: { outline: '3px solid', outlineColor: 'brand.accent', outlineOffset: '3px' },
        },
        '& hr': { borderColor: 'border', marginBlock: '2.5em' },
        // La caja 16:9 se reserva antes de que cargue la miniatura (sin CLS) y
        // la ocupa después el reproductor (lib/youtube-player.ts).
        '& .youtube-embed': {
          position: 'relative',
          aspectRatio: '16 / 9',
          width: '100%',
          overflow: 'hidden',
          borderRadius: 'lg',
          borderWidth: '1px',
          bg: 'black',
        },
        '& .youtube-embed-link': {
          position: 'absolute',
          inset: '0',
          display: 'block',
          color: 'white',
          textDecoration: 'none',
          _focusVisible: { outline: '3px solid', outlineColor: 'brand.accent', outlineOffset: '-3px' },
        },
        '& .youtube-embed-thumbnail': {
          width: '100%',
          height: '100%',
          maxWidth: 'none',
          objectFit: 'cover',
          margin: '0',
          border: '0',
          borderRadius: '0',
        },
        '& .youtube-embed-play': {
          position: 'absolute',
          top: '50%',
          left: '50%',
          width: '68px',
          height: '48px',
          transform: 'translate(-50%, -50%)',
          borderRadius: '12px',
          bg: 'rgba(220, 0, 0, 0.9)',
          transition: 'background-color 0.15s',
          _motionReduce: { transition: 'none' },
        },
        '& .youtube-embed-play::after': {
          content: '""',
          position: 'absolute',
          top: '50%',
          left: '54%',
          transform: 'translate(-50%, -50%)',
          borderStyle: 'solid',
          borderWidth: '10px 0 10px 18px',
          borderColor: 'transparent transparent transparent white',
        },
        '& .youtube-embed-link:hover .youtube-embed-play': { bg: 'rgb(255, 0, 0)' },
        '& .youtube-embed-title': {
          position: 'absolute',
          insetInline: '0',
          top: '0',
          paddingBlock: '0.75em',
          paddingInline: '1em',
          fontWeight: '600',
          lineHeight: '1.4',
          bgGradient: 'to-b',
          gradientFrom: 'blackAlpha.800',
          gradientTo: 'transparent',
        },
        '& .youtube-embed-player': { position: 'absolute', inset: '0', width: '100%', height: '100%', border: '0' },
        '& table': {
          display: 'block',
          maxWidth: '100%',
          overflowX: 'auto',
          borderCollapse: 'collapse',
          fontSize: '0.9375em',
          lineHeight: '1.6',
        },
        '& th, & td': {
          borderWidth: '1px',
          paddingBlock: '0.5em',
          paddingInline: '0.75em',
          textAlign: 'start',
          verticalAlign: 'top',
        },
        '& th': { bg: 'brand.surface', fontWeight: '700' },
        '& tbody tr:nth-of-type(even)': { bg: 'brand.surface' },
      }}
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}
