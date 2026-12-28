package s3

import (
	"strings"
	"testing"
	"time"
)

// The worked example in Amazon's documentation of presigned requests.
func TestLinkMatchesAWSExample(t *testing.T) {
	b := Bucket{Region: "us-east-1", Name: "examplebucket", Key: "AKIAIOSFODNN7EXAMPLE",
		Secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}
	got := b.sign("GET", "test.txt", nil, 24*time.Hour, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	const want = "X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if !strings.HasSuffix(got, want) {
		t.Fatal(got)
	}
}
