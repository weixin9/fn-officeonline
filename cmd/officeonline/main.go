package main

import (
	"log"
	"os"

	"officeonline/internal/officeapp"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	if err := officeapp.Run(); err != nil {
		log.Printf("officeonline exited: %v", err)
		os.Exit(1)
	}
}
