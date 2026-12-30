// Command gaiax prepares and submits the operator's Gaia-X credentials. Run it
// on your own computer: the signing key must never reach a server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"computemesh/internal/gaiax"
)

const usage = `usage: gaiax [-dir DIR] <command>

  init      write an example config.json
  key       make the signing key and a certificate request (request.csr)
  build     check the certificate chain and sign the files into DIR/public
  submit    ask the notary and compliance service (test instances)
            add -production to submit for real
  status    show what is published and until when

The passphrase of the key is read from GAIAX_PASSPHRASE.`

const example = `{
  "domain": "REPLACE.example",
  "context": "https://w3id.org/gaia-x/2.5.0#",
  "company": {"name": "REPLACE", "country": "DE", "street": "REPLACE", "city": "REPLACE", "postal_code": "REPLACE", "number_type": "vat-id", "number": "REPLACE"},
  "gaiax_terms_hash": "REPLACE with the hash in the current Gaia-X registry",
  "service": {"name": "ComputeMesh", "description": "REPLACE", "version": "REPLACE", "provision_type": "public",
    "contact_url": "https://REPLACE", "contact_email": "REPLACE with a business address, it is published",
    "terms_url": "https://REPLACE", "terms_file": "REPLACE with the path of a copy of those terms",
    "privacy_url": "https://REPLACE", "portability_url": "https://REPLACE", "pricing_url": "https://REPLACE",
    "deletion_methods": ["REPLACE"], "deletion_timeframe": "REPLACE"}
}
`

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal("gaiax: ", err)
	}
}

// write creates or replaces a public file.
func write(dir, name string, data []byte) error {
	return os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := flag.String("dir", filepath.Join(home, ".computemesh", "gaiax"), "where the config, key and files are")
	production := flag.Bool("production", false, "submit to the production clearing house")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	flag.Parse()
	// Flags may also follow the command.
	command := flag.Arg(0)
	if command != "" {
		if err := flag.CommandLine.Parse(flag.Args()[1:]); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		return err
	}
	configPath, keyPath, chainPath := filepath.Join(*dir, "config.json"), filepath.Join(*dir, "signing.key"), filepath.Join(*dir, "chain.pem")
	public := filepath.Join(*dir, "public")

	if command == "init" {
		f, err := os.OpenFile(configPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(example)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		fmt.Println("Fill in " + configPath + ", then run: gaiax key")
		return err
	}
	if command == "status" {
		for _, name := range gaiax.Published() {
			state := "missing"
			if info, err := os.Stat(filepath.Join(public, name)); err == nil {
				state = "written " + info.ModTime().Format("2006-01-02") + ", renew within a year"
			}
			fmt.Printf("%-28s %s\n", name, state)
		}
		return nil
	}
	if command != "key" && command != "build" && command != "submit" {
		flag.Usage()
		return errors.New("unknown command")
	}

	var config gaiax.Config
	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("%w (run: gaiax init)", err)
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("%s: %w", configPath, err)
	}
	if err := config.Check(); err != nil {
		return err
	}
	passphrase := os.Getenv("GAIAX_PASSPHRASE")
	if passphrase == "" {
		return errors.New("set GAIAX_PASSPHRASE (read -rs GAIAX_PASSPHRASE; export GAIAX_PASSPHRASE)")
	}
	if command == "key" {
		csr, err := gaiax.NewKey(keyPath, passphrase, config.Company.Name, config.Company.Country, config.Domain)
		if err != nil {
			return err
		}
		fmt.Println("Send " + filepath.Join(*dir, "request.csr") + " to a Gaia-X approved trust service provider.\nSave the chain they return (leaf, intermediate, root) as " + chainPath + ".\nBack up signing.key and its passphrase separately.")
		return write(*dir, "request.csr", csr)
	}

	key, err := gaiax.LoadKey(keyPath, passphrase)
	if err != nil {
		return err
	}
	chain, err := os.ReadFile(chainPath)
	if err != nil {
		return err
	}
	expires, err := gaiax.CheckChain(chain, key, config.Domain, time.Now())
	if err != nil {
		return err
	}
	terms, err := os.ReadFile(config.Service.TermsFile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(public, 0o755); err != nil {
		return err
	}
	if command == "build" {
		did, err := config.DIDDocument(&key.PublicKey)
		if err != nil {
			return err
		}
		if err := errors.Join(write(public, "did.json", did), write(public, "x509CertificateChain.pem", chain)); err != nil {
			return err
		}
		for name, credential := range config.Credentials(terms, time.Now()) {
			signed, err := config.Sign(key, "vc", credential)
			if err != nil {
				return err
			}
			if err := write(public, name, []byte(signed)); err != nil {
				return err
			}
		}
		fmt.Println("Signed into " + public + ". The certificate runs out on " + expires.Format("2006-01-02") + ".\nCopy that folder to the server, then run: gaiax submit")
		return nil
	}

	clearing := gaiax.Lab
	if *production {
		clearing = gaiax.Production
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	number, err := clearing.Number(ctx, config)
	if err != nil {
		return fmt.Errorf("notary: %w", err)
	}
	if err := write(public, gaiax.NumberFile, []byte(number)); err != nil {
		return err
	}
	var tokens []string
	for _, name := range []string{gaiax.LegalPersonFile, gaiax.NumberFile, gaiax.TermsFile, gaiax.OfferingFile} {
		t, err := os.ReadFile(filepath.Join(public, name))
		if err != nil {
			return fmt.Errorf("%w (run: gaiax build)", err)
		}
		tokens = append(tokens, string(t))
	}
	presentation, err := config.Presentation(key, tokens)
	if err != nil {
		return err
	}
	if err := write(*dir, gaiax.PresentationFile, []byte(presentation)); err != nil {
		return err
	}
	result, err := clearing.Comply(ctx, config, presentation)
	if err != nil {
		return fmt.Errorf("compliance: %w", err)
	}
	// A test result must never be published as if it were real.
	if !*production {
		fmt.Println("The TEST compliance service accepted the submission. This is not Gaia-X compliance.")
		return write(*dir, "test-"+gaiax.ComplianceFile, []byte(result))
	}
	fmt.Println("Compliance credential received. Copy the public folder to the server again.")
	return write(public, gaiax.ComplianceFile, []byte(result))
}
