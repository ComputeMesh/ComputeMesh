package api

import (
	"slices"
	"strconv"
	"testing"

	"computemesh/internal/store"
)

func TestAudienceNames(t *testing.T) {
	a := store.Audience{Companies: []string{" Example-Labs ", "acme", "ACME"}}
	if err := checkAudience(&a); err != "" || !slices.Equal(a.Companies, []string{"acme", "example-labs"}) {
		t.Fatal(err, a.Companies)
	}
	many := make([]string, 201)
	for i := range many {
		many[i] = strconv.Itoa(i)
	}
	for _, bad := range [][]string{{""}, {"a/b"}, many} {
		if checkAudience(&store.Audience{Companies: bad}) == "" {
			t.Error("accepted ", len(bad), bad[0])
		}
	}
}
