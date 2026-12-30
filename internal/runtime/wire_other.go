//go:build !linux

package runtime

import (
	"errors"
	"net"
	"os"
)

var errWire = errors.New("closed networks need a Linux machine")

func copySelf(string) error                    { return errWire }
func takeCard(*net.UnixConn) (*os.File, error) { return nil, errWire }
func RunWire([]string) error                   { return errWire }
