package main

import (
	"log"

	"github.com/amlun/sweep/internal/ui"
)

func main() {
	if err := ui.Run(); err != nil {
		log.Fatal(err)
	}
}
