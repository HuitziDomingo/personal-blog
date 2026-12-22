import { canonicalYouTubeUrl, youtubeVideoId } from './youtube-url';

const ID = 'dQw4w9WgXcQ';

describe('youtubeVideoId (ADR-042, punto 14)', () => {
  it.each([
    `https://www.youtube.com/watch?v=${ID}`,
    `https://youtube.com/watch?v=${ID}`,
    `https://m.youtube.com/watch?v=${ID}`,
    `https://WWW.YouTube.com/watch?v=${ID}`,
    `  https://www.youtube.com/watch?v=${ID}  `,
    `https://www.youtube.com/watch?v=${ID}&t=30s&list=PL123&si=abc`,
    `https://www.youtube.com/watch?feature=share&v=${ID}`,
    `https://youtu.be/${ID}`,
    `https://youtu.be/${ID}?si=xyz&t=10`,
    `https://www.youtube.com/shorts/${ID}`,
    `https://www.youtube.com/live/${ID}?feature=share`,
    `https://www.youtube.com/embed/${ID}`,
    `https://www.youtube-nocookie.com/embed/${ID}`,
    `https://youtube-nocookie.com/embed/${ID}/`,
  ])('acepta %s', (input) => {
    expect(youtubeVideoId(input)).toBe(ID);
    expect(canonicalYouTubeUrl(input)).toBe(`https://www.youtube.com/watch?v=${ID}`);
  });

  it.each([
    ['http', `http://www.youtube.com/watch?v=${ID}`],
    ['otro dominio', `https://www.youtube.com.evil.test/watch?v=${ID}`],
    ['subdominio raro', `https://music.youtube.com/watch?v=${ID}`],
    ['dominio parecido', `https://youtube.co/watch?v=${ID}`],
    ['con credenciales', `https://user@www.youtube.com/watch?v=${ID}`],
    ['con puerto', `https://www.youtube.com:8443/watch?v=${ID}`],
    ['canal', 'https://www.youtube.com/@huitzi'],
    ['lista sin video', 'https://www.youtube.com/playlist?list=PL1234567890'],
    ['watch sin v', 'https://www.youtube.com/watch?list=PL1234567890'],
    ['ID corto', 'https://www.youtube.com/watch?v=dQw4w9WgXc'],
    ['ID largo', 'https://www.youtube.com/watch?v=dQw4w9WgXcQQ'],
    ['ID con otros caracteres', 'https://youtu.be/dQw4w9WgX%3C'],
    ['nocookie sin embed', `https://www.youtube-nocookie.com/watch?v=${ID}`],
    ['youtu.be con subruta', `https://youtu.be/${ID}/extra`],
    ['javascript', `javascript:alert('${ID}')`],
    ['texto', 'mi video'],
    ['vacío', ''],
  ])('rechaza %s', (_name, input) => {
    expect(youtubeVideoId(input)).toBeNull();
    expect(canonicalYouTubeUrl(input)).toBeNull();
  });
});
