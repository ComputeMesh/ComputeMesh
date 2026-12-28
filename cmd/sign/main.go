// Command sign signs agent builds so that machines will install them. Keep its
// key away from the server: whoever holds it can run code on every machine.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"computemesh/internal/update"
)

func main() {
	keyPath := flag.String("key", "", "key file, created if missing")
	version := flag.Int64("version", 0, "version of the builds")
	public := flag.Bool("public", false, "print the public key and exit")
	flag.Parse()
	seed, err := os.ReadFile(*keyPath)
	if errors.Is(err, os.ErrNotExist) {
		seed = make([]byte, ed25519.SeedSize)
		if _, err = rand.Read(seed); err == nil {
			err = os.WriteFile(*keyPath, seed, 0o600)
		}
	}
	if err != nil || len(seed) != ed25519.SeedSize {
		log.Fatal("cannot use the key file: ", err)
	}
	key := ed25519.NewKeyFromSeed(seed)
	if *public {
		fmt.Println(base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
		return
	}
	for _, file := range flag.Args() {
		binary, err := os.ReadFile(file)
		if err != nil {
			log.Fatal(err)
		}
		data, _ := json.Marshal(update.Sign(key, filepath.Base(file), *version, binary))
		if err := os.WriteFile(file+".json", data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
