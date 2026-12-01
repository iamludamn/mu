package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/store"
)

func main() {
	dir := flag.String("dir", "", "existing local Markdown folder")
	server := flag.String("server", os.Getenv("MU_SYNC_URL"), "Mu server URL (or MU_SYNC_URL)")
	flag.Parse()
	if *dir == "" {
		log.Fatal("pass -dir with your notes folder")
	}
	if _, err := os.Stat(*dir); err != nil {
		log.Fatal(err)
	}
	client, err := cloud.NewClient(*server, os.Getenv("MU_SYNC_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}
	files, err := store.Open(*dir)
	if err != nil {
		log.Fatal(err)
	}
	defer files.Close()
	config, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	state, err := files.SyncStatePath(filepath.Join(config, "Mu"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	result, err := client.Sync(ctx, files, state)
	fmt.Println(result)
	if err != nil {
		log.Fatal(err)
	}
}
