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
	config, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	configDir := filepath.Join(config, "Mu")
	var profile *cloud.Config
	if *server == "" {
		profile, err = cloud.LoadConfig(configDir)
		if err != nil {
			log.Fatal(err)
		}
		if profile != nil && *dir == "" {
			*dir = profile.Directory
		}
	}
	if *dir == "" {
		log.Fatal("pass -dir with your notes folder or configure Mu/sync.json")
	}
	if _, err := os.Stat(*dir); err != nil {
		log.Fatal(err)
	}
	var client *cloud.Client
	if profile != nil {
		if !profile.Matches(*dir) {
			log.Fatal("this directory does not match Mu/sync.json; pass -server and provide its token to sync a different directory")
		}
		client, err = profile.Client()
	} else {
		client, err = cloud.ClientFromTokenFile(*server, os.Getenv("MU_SYNC_TOKEN_FILE"), os.Getenv("MU_SYNC_TOKEN"))
	}
	if err != nil {
		log.Fatal(err)
	}
	files, err := store.Open(*dir)
	if err != nil {
		log.Fatal(err)
	}
	defer files.Close()
	state, err := files.SyncStatePath(configDir)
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
