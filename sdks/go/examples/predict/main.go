// Minimal Go SDK example — authenticate, then call a capability.
//
// Source of the "Go SDK" tab in the docs portal's Getting Started page (P-114).
// Keep it runnable so it can be pasted straight in.
//
//	go get github.com/aiforge/aiforge-go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/aiforge/aiforge-go"
)

func main() {
	host := os.Getenv("AIFORGE_HOST")
	if host == "" {
		host = "http://localhost:8080"
	}

	client := aiforge.New(host)
	// Or skip login and pass a long-lived API token instead:
	//   client := aiforge.New(host, aiforge.WithToken("aif_ab12cd34.<secret>"))

	ctx := context.Background()
	if _, err := client.Login(ctx, os.Getenv("AIFORGE_EMAIL"), os.Getenv("AIFORGE_PASSWORD")); err != nil {
		log.Fatal(err)
	}

	capability := os.Getenv("AIFORGE_CAPABILITY")
	if capability == "" {
		capability = "CAPABILITY_KEY"
	}
	res, err := client.Predict(ctx, capability, map[string]any{"age": 30, "income": 50000})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(res.Outputs)
}
