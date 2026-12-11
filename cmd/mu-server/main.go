package main

import (
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/iamludamn/mu/internal/backend"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8787", "HTTP listen address")
	db := flag.String("db", "mu.db", "persistent notebook database")
	publicURL := flag.String("public-url", os.Getenv("MU_PUBLIC_URL"), "external HTTPS notebook URL behind a reverse proxy")
	webDir := flag.String("web-dir", os.Getenv("MU_WEB_DIR"), "serve the standalone Mu web build at /app/ from this directory")
	flag.Parse()
	token, err := serverToken(os.Getenv("MU_SYNC_TOKEN_FILE"), os.Getenv("MU_SYNC_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}
	notebook, err := backend.Open(*db)
	if err != nil {
		log.Fatal(err)
	}
	defer notebook.Close()
	var web http.Handler
	if *webDir != "" {
		root, err := os.OpenRoot(*webDir)
		if err != nil {
			log.Fatal(err)
		}
		defer root.Close()
		web, err = webClient(root)
		if err != nil {
			log.Fatal(err)
		}
	}
	handler, err := notebook.PublicHandlerWithWeb(token, *publicURL, web)
	if err != nil {
		log.Fatal(err)
	}
	server := http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second}
	log.Printf("Mu notebook listening on %s", *listen)
	log.Fatal(server.ListenAndServe())
}

func serverToken(file, value string) (string, error) {
	if file != "" {
		contents, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		value = string(contents)
		if strings.HasSuffix(value, "\n") {
			value = strings.TrimSuffix(value[:len(value)-1], "\r")
		}
	}
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("set a single-line bearer token with MU_SYNC_TOKEN_FILE or MU_SYNC_TOKEN")
	}
	return value, nil
}
