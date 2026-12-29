// Command guest is the first and only program of a confidential virtual machine.
// Its bytes are part of what the processor measures.
package main

import "computemesh/internal/guest"

func main() { guest.Confidential() }
