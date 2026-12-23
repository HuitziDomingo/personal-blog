// Package localdisk implementa domain.FileStore en un directorio local, solo
// para desarrollo (ADR-026, punto 3, y ADR-028, punto 5). La API sirve ese
// directorio bajo /media/, en su propio origen: nunca el de la web ni el del
// admin.
package localdisk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

const (
	dirPermissions  = 0o750
	filePermissions = 0o640

	// mediaPolicy no deja ejecutar nada a un archivo abierto en el navegador:
	// sin scripts, sin plugins y en un origen opaco.
	mediaPolicy = "default-src 'none'; sandbox"
)

// fileKind es un tipo de archivo que el almacén acepta: el patrón de sus
// claves y las cabeceras con que se sirve. El disco no guarda metadatos, así
// que las cabeceras salen de la clave.
type fileKind struct {
	pattern     *regexp.Regexp
	contentType string
	disposition func(key string) string
}

// kinds son las claves que generan los services. Con ellas ninguna clave sale
// del directorio; os.Root lo garantiza además.
var kinds = []fileKind{
	{
		// cv/<idioma>/<hash>.pdf (ADR-028).
		pattern:     regexp.MustCompile(`^cv/(es|en)/[0-9a-f]{24}\.pdf$`),
		contentType: "application/pdf",
		disposition: func(key string) string {
			return fmt.Sprintf("attachment; filename=%q", "cv-"+strings.Split(key, "/")[1]+".pdf")
		},
	},
	// covers/<post>/<hash>.<ext> (ADR-026): la imagen del proveedor tal cual,
	// que la web muestra en un <img>.
	coverKind("jpg", "image/jpeg"),
	coverKind("png", "image/png"),
	coverKind("webp", "image/webp"),
	// images/<hash>.<ext> (ADR-040): imágenes en línea, ya recodificadas.
	inlineImageKind("jpg", "image/jpeg"),
	inlineImageKind("png", "image/png"),
}

func inlineImageKind(ext, contentType string) fileKind {
	return fileKind{
		pattern:     regexp.MustCompile(`^images/[0-9a-f]{24}\.` + ext + `$`),
		contentType: contentType,
		disposition: func(string) string { return "inline" },
	}
}

func coverKind(ext, contentType string) fileKind {
	return fileKind{
		pattern:     regexp.MustCompile(`^covers/[0-9a-f]{24}/[0-9a-f]{24}\.` + ext + `$`),
		contentType: contentType,
		disposition: func(string) string { return "inline" },
	}
}

func kindOf(key string) (fileKind, bool) {
	for _, kind := range kinds {
		if kind.pattern.MatchString(key) {
			return kind, true
		}
	}

	return fileKind{}, false
}

// Store guarda los archivos en un directorio.
type Store struct {
	root    *os.Root
	baseURL string
}

var _ domain.FileStore = (*Store)(nil)

// New crea el directorio si no existe y lo abre con os.Root, que impide
// escribir fuera de él aunque una clave tuviera "..". baseURL es la URL bajo
// la que se sirve, por ejemplo http://localhost:8080/media.
func New(dir, baseURL string) (*Store, error) {
	if dir == "" || baseURL == "" {
		return nil, errors.New("local file store needs a directory and a base url")
	}

	if err := os.MkdirAll(dir, dirPermissions); err != nil {
		return nil, fmt.Errorf("create file directory: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open file directory: %w", err)
	}

	return &Store{root: root, baseURL: strings.TrimRight(baseURL, "/")}, nil
}

// Put escribe el archivo y devuelve su URL.
func (s *Store) Put(_ context.Context, file domain.StoredFile) (string, error) {
	kind, ok := kindOf(file.Key)
	if !ok || file.ContentType != kind.contentType {
		return "", fmt.Errorf("local put: invalid key %q or content type %q", file.Key, file.ContentType)
	}

	if err := s.root.MkdirAll(path.Dir(file.Key), dirPermissions); err != nil {
		return "", fmt.Errorf("local put: %w", err)
	}

	if err := s.root.WriteFile(file.Key, file.Data, filePermissions); err != nil {
		return "", fmt.Errorf("local put: %w", err)
	}

	return s.baseURL + "/" + file.Key, nil
}

// Get lee el archivo de la clave, como mucho maxBytes.
func (s *Store) Get(_ context.Context, key string, maxBytes int64) ([]byte, error) {
	if _, ok := kindOf(key); !ok {
		return nil, fmt.Errorf("local get: invalid key %q", key)
	}

	file, err := s.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("local get %q: %w", key, domain.ErrFileNotFound)
	}

	if err != nil {
		return nil, fmt.Errorf("local get: %w", err)
	}

	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("local get: read: %w", err)
	}

	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("local get: file is larger than %d bytes", maxBytes)
	}

	return data, nil
}

// KeyOf reconoce las URLs que devuelve Put: la URL base y una clave aceptada.
func (s *Store) KeyOf(url string) (string, bool) {
	key, ok := strings.CutPrefix(url, s.baseURL+"/")
	if _, known := kindOf(key); !ok || !known {
		return "", false
	}

	return key, true
}

// Handler sirve el directorio, sin listados: solo las claves exactas, con su
// tipo, como descarga y sin que el navegador adivine el tipo.
func (s *Store) Handler() http.Handler {
	files := http.FileServerFS(s.root.FS())

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")

		kind, ok := kindOf(key)
		if !ok {
			http.NotFound(w, r)

			return
		}

		header := w.Header()
		header.Set("Content-Type", kind.contentType)
		header.Set("Content-Disposition", kind.disposition(key))
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Content-Security-Policy", mediaPolicy)

		files.ServeHTTP(w, r)
	})
}

// Close cierra el directorio.
func (s *Store) Close() error {
	if err := s.root.Close(); err != nil {
		return fmt.Errorf("close file directory: %w", err)
	}

	return nil
}
