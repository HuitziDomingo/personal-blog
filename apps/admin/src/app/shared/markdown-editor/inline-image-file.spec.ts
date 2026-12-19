import { inlineImageFileProblem } from './inline-image-file';

const MB = 1024 * 1024;

function file(type: string, size: number): File {
  return new File([new Uint8Array(size)], 'imagen', { type });
}

describe('inlineImageFileProblem', () => {
  it.each(['image/jpeg', 'image/png'])('acepta %s de hasta 2 MB', (type) => {
    expect(inlineImageFileProblem(file(type, 2 * MB))).toBeNull();
  });

  it.each(['image/webp', 'image/gif', 'image/svg+xml', 'application/pdf', ''])('rechaza el tipo %j', (type) => {
    expect(inlineImageFileProblem(file(type, 10))).toBe('La imagen debe ser un JPEG o un PNG.');
  });

  it('rechaza un archivo vacío', () => {
    expect(inlineImageFileProblem(file('image/png', 0))).toBe('El archivo está vacío.');
  });

  it('rechaza más de 2 MB', () => {
    expect(inlineImageFileProblem(file('image/png', 2 * MB + 1))).toBe('La imagen pesa más de 2 MB.');
  });
});
