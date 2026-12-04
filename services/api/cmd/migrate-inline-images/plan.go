package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
)

// imageContentTypes es el Content-Type de cada extensión de imagen que se
// migra. Son los formatos que GCS sirve tal cual y el navegador muestra.
var imageContentTypes = map[string]string{
	".webp": "image/webp",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
}

var (
	// markdownImage es una imagen de Markdown: ![alt](url "título"). El
	// grupo 1 es la URL, opcionalmente entre < >.
	markdownImage = regexp.MustCompile(`!\[[^\]]*\]\(\s*<?([^)\s>]+)>?(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)`)
	// htmlImage es el src de un <img> en HTML dentro del Markdown.
	htmlImage = regexp.MustCompile(`(?i)<img\b[^>]*?\ssrc\s*=\s*["']([^"']+)["']`)
)

// keyPattern son las claves que el comando escribe en el bucket.
var keyPattern = regexp.MustCompile(`^posts/[0-9a-f]{24}/[0-9a-f]{24}\.(webp|png|jpg|jpeg|gif)$`)

// upload es un archivo de public/ que va al bucket.
type upload struct {
	key, path, contentType string
}

// postPlan es lo que se hace con un post.
type postPlan struct {
	post    mongodb.PostContent
	content string            // el contenido con las URLs reescritas
	images  map[string]upload // por URL original
}

// localImageURL dice si una URL apunta a un archivo del propio sitio: una ruta
// absoluta (/img/...), sin host, consulta ni ancla. Las URLs con host ya
// cargan desde cualquier origen y no se tocan.
func localImageURL(raw string) bool {
	return strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") && !strings.ContainsAny(raw, "?#\\")
}

// imageURLs son las URLs de imagen locales del contenido, sin repetir, en orden.
func imageURLs(content string) []string {
	var urls []string

	seen := map[string]bool{}

	for _, pattern := range []*regexp.Regexp{markdownImage, htmlImage} {
		for _, match := range pattern.FindAllStringSubmatch(content, -1) {
			if raw := match[1]; localImageURL(raw) && !seen[raw] {
				seen[raw] = true
				urls = append(urls, raw)
			}
		}
	}

	return urls
}

// rewrite cambia las URLs de imagen por las del mapa, solo dentro de las
// imágenes: un link o un texto con la misma ruta no cambia.
func rewrite(content string, urls map[string]string) string {
	for _, pattern := range []*regexp.Regexp{markdownImage, htmlImage} {
		content = pattern.ReplaceAllStringFunc(content, func(image string) string {
			indexes := pattern.FindStringSubmatchIndex(image)
			start, end := indexes[2], indexes[3]

			replacement, ok := urls[image[start:end]]
			if !ok {
				return image
			}

			return image[:start] + replacement + image[end:]
		})
	}

	return content
}

// buildPlan arma el plan de cada post con imágenes locales. Si falta algún
// archivo o no es una imagen válida, devuelve todos los problemas y ningún
// plan: el comando no escribe nada a medias.
func buildPlan(posts []mongodb.PostContent, publicDir, publicBaseURL string) ([]postPlan, []string) {
	var (
		plans    []postPlan
		problems []string
	)

	for _, post := range posts {
		urls := imageURLs(post.Content)
		if len(urls) == 0 {
			continue
		}

		plan := postPlan{post: post, images: map[string]upload{}}
		newURLs := map[string]string{}

		for _, raw := range urls {
			file, problem := checkFile(publicDir, post.ID, raw)
			if problem != "" {
				problems = append(problems, fmt.Sprintf("%s: %s", post.Slug, problem))

				continue
			}

			plan.images[raw] = file
			newURLs[raw] = publicBaseURL + "/" + file.key
		}

		plan.content = rewrite(post.Content, newURLs)
		plans = append(plans, plan)
	}

	if len(problems) > 0 {
		return nil, problems
	}

	return plans, nil
}

// checkFile busca la imagen de la URL en public/ y arma su clave en el
// bucket: posts/<id del post>/<24 hex del SHA-256>.<ext>. La clave depende
// del contenido, así que volver a subirla es subir lo mismo.
func checkFile(publicDir, postID, raw string) (upload, string) {
	clean := path.Clean(raw)
	if clean != raw || strings.Contains(clean, "..") {
		return upload{}, fmt.Sprintf("%s: ruta no canónica", raw)
	}

	ext := strings.ToLower(path.Ext(clean))

	contentType, ok := imageContentTypes[ext]
	if !ok {
		return upload{}, fmt.Sprintf("%s: extensión sin Content-Type conocido", raw)
	}

	filePath := filepath.Join(publicDir, filepath.FromSlash(strings.TrimPrefix(clean, "/")))

	data, err := os.ReadFile(filePath) //nolint:gosec // Ruta canónica bajo el public/ local de quien corre el comando.
	if err != nil {
		return upload{}, fmt.Sprintf("%s: no está en %s", raw, publicDir)
	}

	if sniffed := http.DetectContentType(data); sniffed != contentType {
		return upload{}, fmt.Sprintf("%s: el contenido es %s y la extensión dice %s", raw, sniffed, contentType)
	}

	sum := sha256.Sum256(data)
	key := "posts/" + postID + "/" + hex.EncodeToString(sum[:])[:24] + ext

	if !keyPattern.MatchString(key) {
		return upload{}, fmt.Sprintf("%s: clave inválida %s", raw, key)
	}

	return upload{key: key, path: filePath, contentType: contentType}, ""
}

// report escribe una línea del informe.
func report(out io.Writer, format string, args ...any) error {
	if _, err := fmt.Fprintf(out, format+"\n", args...); err != nil {
		return fmt.Errorf("write report: %w", err)
	}

	return nil
}
