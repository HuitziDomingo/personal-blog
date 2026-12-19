package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// Almacenes de archivos (FILES_STORE).
const (
	// FilesStoreNone es el valor por defecto: sin almacén, subir el CV o
	// aceptar una portada responde 503 y el resto de la API funciona.
	FilesStoreNone = ""
	// FilesStoreLocal es un directorio servido por la API en /media/, solo
	// para desarrollo.
	FilesStoreLocal = "local"
	// FilesStoreGCS es el bucket de producción (ADR-026 y ADR-028): uno solo
	// para las portadas (covers/), los CV (cv/) y las imágenes en línea
	// (images/, ADR-040).
	FilesStoreGCS = "gcs"
)

// Valores por defecto del límite de subidas del CV (ADR-028, punto 4): pocas
// subidas, porque cada una lee hasta 2 MB.
const (
	defaultCVUploadsRateLimitMax           = 10
	defaultCVUploadsRateLimitWindowMinutes = 60
)

// Valores por defecto del límite de subidas de imágenes en línea (ADR-040,
// punto 6): 30 por hora.
const (
	defaultImageUploadsRateLimitMax           = 30
	defaultImageUploadsRateLimitWindowMinutes = 60
)

// Files es la configuración del almacenamiento de archivos, compartido por las
// portadas (ADR-026) y el CV (ADR-028), y de las subidas del CV.
type Files struct {
	// Store es FilesStoreNone, FilesStoreLocal o FilesStoreGCS.
	Store string
	// GCSBucket y GCSPublicURL solo se usan con FilesStoreGCS. GCSPublicURL
	// vacía es https://storage.googleapis.com.
	GCSBucket    string
	GCSPublicURL string
	// LocalDir y LocalBaseURL solo se usan con FilesStoreLocal.
	LocalDir     string
	LocalBaseURL string
	// CVUploadsMax subidas del CV por usuario cada CVUploadsWindow.
	CVUploadsMax    int
	CVUploadsWindow time.Duration
	// ImageUploadsMax subidas de imágenes en línea por usuario cada
	// ImageUploadsWindow (ADR-040).
	ImageUploadsMax    int
	ImageUploadsWindow time.Duration
}

// loadFiles lee FILES_STORE, FILES_GCS_BUCKET, FILES_GCS_PUBLIC_URL,
// FILES_LOCAL_DIR, FILES_LOCAL_BASE_URL, RATE_LIMIT_CV_UPLOADS_MAX,
// RATE_LIMIT_CV_UPLOADS_WINDOW_MINUTES, RATE_LIMIT_IMAGE_UPLOADS_MAX y
// RATE_LIMIT_IMAGE_UPLOADS_WINDOW_MINUTES.
func loadFiles() (Files, error) {
	maxUploads, err := positiveInt("RATE_LIMIT_CV_UPLOADS_MAX", defaultCVUploadsRateLimitMax)
	if err != nil {
		return Files{}, err
	}

	windowMinutes, err := positiveInt("RATE_LIMIT_CV_UPLOADS_WINDOW_MINUTES", defaultCVUploadsRateLimitWindowMinutes)
	if err != nil {
		return Files{}, err
	}

	maxImageUploads, err := positiveInt("RATE_LIMIT_IMAGE_UPLOADS_MAX", defaultImageUploadsRateLimitMax)
	if err != nil {
		return Files{}, err
	}

	imageWindowMinutes, err := positiveInt("RATE_LIMIT_IMAGE_UPLOADS_WINDOW_MINUTES", defaultImageUploadsRateLimitWindowMinutes)
	if err != nil {
		return Files{}, err
	}

	files := Files{
		Store:           strings.TrimSpace(os.Getenv("FILES_STORE")),
		GCSBucket:       strings.TrimSpace(os.Getenv("FILES_GCS_BUCKET")),
		GCSPublicURL:    strings.TrimSpace(os.Getenv("FILES_GCS_PUBLIC_URL")),
		LocalDir:        strings.TrimSpace(os.Getenv("FILES_LOCAL_DIR")),
		LocalBaseURL:    strings.TrimSpace(os.Getenv("FILES_LOCAL_BASE_URL")),
		CVUploadsMax:    maxUploads,
		CVUploadsWindow: time.Duration(windowMinutes) * time.Minute,

		ImageUploadsMax:    maxImageUploads,
		ImageUploadsWindow: time.Duration(imageWindowMinutes) * time.Minute,
	}

	switch files.Store {
	case FilesStoreNone:
		return files, nil
	case FilesStoreLocal:
		if files.LocalDir == "" || files.LocalBaseURL == "" {
			return Files{}, fmt.Errorf("FILES_STORE=local needs FILES_LOCAL_DIR and FILES_LOCAL_BASE_URL")
		}

		if parsed, err := url.Parse(files.LocalBaseURL); err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return Files{}, fmt.Errorf("invalid FILES_LOCAL_BASE_URL %q: must be an http or https url", files.LocalBaseURL)
		}

		return files, nil
	case FilesStoreGCS:
		if files.GCSBucket == "" {
			return Files{}, fmt.Errorf("FILES_STORE=gcs needs FILES_GCS_BUCKET")
		}

		if files.GCSPublicURL != "" {
			if parsed, err := url.Parse(files.GCSPublicURL); err != nil || parsed.Scheme != "https" || parsed.Host == "" {
				return Files{}, fmt.Errorf("invalid FILES_GCS_PUBLIC_URL %q: must be an https url", files.GCSPublicURL)
			}
		}

		return files, nil
	default:
		return Files{}, fmt.Errorf("invalid FILES_STORE %q: must be empty, local or gcs", files.Store)
	}
}
