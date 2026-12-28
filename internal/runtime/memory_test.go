package runtime

import (
	"math"
	"strconv"
	"testing"
)

func TestVMMemoryIsWholeMiB(t *testing.T) {
	for mb := 16; mb <= 4096; mb++ {
		gib, err := strconv.ParseFloat(vmMemory(mb), 64)
		if err != nil || gib*1024 != math.Trunc(gib*1024) {
			t.Fatalf("%d MB gives %s GiB", mb, vmMemory(mb))
		}
	}
}
