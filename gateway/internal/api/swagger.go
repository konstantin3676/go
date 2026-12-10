package api

import (
	"embed"
	"io/fs"
	"net/http"
)

// Swagger UI assets are from swagger-ui-dist 5.36.0.
//
//go:embed docs
var swaggerFiles embed.FS

func SwaggerUI() http.Handler {
	files, err := fs.Sub(swaggerFiles, "docs")
	if err != nil {
		panic(err)
	}
	return http.StripPrefix("/docs/", http.FileServerFS(files))
}
