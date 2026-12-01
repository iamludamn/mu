package main

import (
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
	flag.Parse()
	token := os.Getenv("MU_SYNC_TOKEN")
	if strings.TrimSpace(token) == "" {
		log.Fatal("set MU_SYNC_TOKEN before starting the server")
	}
	notebook, err := backend.Open(*db)
	if err != nil {
		log.Fatal(err)
	}
	defer notebook.Close()
	server := http.Server{Addr: *listen, Handler: notebook.Handler(token), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second}
	log.Printf("Mu notebook listening on %s", *listen)
	log.Fatal(server.ListenAndServe())
}
