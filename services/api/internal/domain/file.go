package domain

import (
	"context"
	"errors"
)

// Errores del almacenamiento de archivos. Los dos se responden con 503.
var (
	// ErrFileStorageDisabled indica que la API arrancó sin almacenamiento de
	// archivos configurado: no hay dónde guardar lo que se sube.
	ErrFileStorageDisabled = errors.New("file storage is not configured")

	// ErrFileStorageUnavailable indica que el almacenamiento falló al guardar
	// o al leer.
	ErrFileStorageUnavailable = errors.New("file storage is unavailable")

	// ErrFileNotFound indica que Get no encontró la clave. No se responde tal
	// cual: el service decide qué significa.
	ErrFileNotFound = errors.New("file not found")
)

// StoredFile es un archivo para guardar: su clave dentro del almacén, generada
// por la API, sus cabeceras y sus bytes, ya verificados.
type StoredFile struct {
	Key         string
	ContentType string
	// ContentDisposition se sirve con el archivo. Con attachment, el
	// navegador lo descarga en vez de abrirlo en el origen del almacén.
	ContentDisposition string
	Data               []byte
}

// FileStore es el puerto del almacenamiento de archivos públicos (ADR-026,
// punto 3, y ADR-028, punto 5): GCS en producción y un directorio en
// desarrollo. Put guarda el archivo y devuelve su URL pública, que es de otro
// origen que la web y el admin. Guardar dos veces la misma clave no es un
// error: la clave incluye el hash de los bytes.
//
// Get y KeyOf sirven para usar un archivo ya subido sin confiar en el cliente
// (ADR-042, puntos 3 y 4): KeyOf reconoce solo URLs que este almacén devolvió
// y Get lee sus bytes para verificarlos.
type FileStore interface {
	Put(ctx context.Context, file StoredFile) (string, error)
	// Get devuelve los bytes de la clave, como mucho maxBytes: un archivo más
	// grande es un error. ErrFileNotFound si la clave no existe.
	Get(ctx context.Context, key string, maxBytes int64) ([]byte, error)
	// KeyOf devuelve la clave de una URL pública con la forma exacta que
	// devuelve Put, o false si la URL no es de este almacén o su clave no es
	// de un tipo de archivo que el almacén acepta.
	KeyOf(url string) (string, bool)
}
