package agent

import "testing"

func TestPublicOnly(t *testing.T) {
	for _, a := range []string{"127.0.0.1:443", "10.0.0.5:443", "192.168.1.1:443", "172.16.0.1:443", "169.254.169.254:443", "100.64.0.1:443", "[::1]:443", "[::ffff:10.0.0.1]:443", "0.0.0.0:443"} {
		if public("tcp", a, nil) == nil {
			t.Errorf("%s was allowed", a)
		}
	}
	if err := public("tcp", "1.1.1.1:443", nil); err != nil {
		t.Error(err)
	}
}
