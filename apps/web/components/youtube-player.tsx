'use client';

import { useEffect } from 'react';

import { playYouTube } from '@/lib/youtube-player';

/**
 * Escucha los clics en las fachadas de video del post (ADR-042, punto 17). No
 * pinta nada: el HTML de la fachada ya viene del servidor, y sin JavaScript el
 * link abre el video en YouTube.
 */
export function YouTubePlayer() {
  useEffect(() => {
    const onClick = (event: MouseEvent) => {
      playYouTube(event);
    };
    document.addEventListener('click', onClick);

    return () => {
      document.removeEventListener('click', onClick);
    };
  }, []);

  return null;
}
