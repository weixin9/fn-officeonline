package main

import (
	"log"
	"os"

	"officeonline/internal/relaysvc"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	if err := relaysvc.Run(); err != nil {
		log.Printf("officeonline-relay exited: %v", err)
		os.Exit(1)
	}
}
