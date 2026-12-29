package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"computemesh/internal/confidential"
	"computemesh/internal/confidential/verify"
	"computemesh/internal/runtime"
)

// checkConfidential starts an empty guest and checks it as a customer would, so
// a machine customers would refuse is never listed.
func checkConfidential(ctx context.Context, dir string) error {
	ctx, stop := context.WithTimeout(ctx, 5*time.Minute)
	defer stop()
	c := runtime.Confidential{Dir: dir}
	if err := c.Prepare(ctx); err != nil {
		return err
	}
	log.Print("starting a test virtual machine and checking its evidence")
	evidence, err := c.Evidence(ctx)
	if err != nil {
		return err
	}
	known, err := confidential.Published()
	if err != nil {
		return err
	}
	machine, err := verify.Check(ctx, evidence, 1, known, verify.Options())
	if err != nil {
		return fmt.Errorf("customers would refuse this machine: %w", err)
	}
	log.Printf("the machine passes the check: %s, chip %s", machine.Processor, machine.Chip)
	return nil
}
