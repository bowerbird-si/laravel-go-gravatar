package gravatar

import "testing"

func TestAvatarAllocations(t *testing.T) {
	for _, tc := range []struct {
		name, email string
		hash, url   float64
	}{
		{"lowercase ASCII", "someone@example.com", 2, 3},
		{"mixed-case ASCII", "Someone@Example.COM", 6, 7},
		{"internationalized domain", "someone@bücher.example", 10, 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var g Gravatar
			if _, err := g.URL(tc.email); err != nil {
				t.Fatal(err)
			}
			hash := testing.AllocsPerRun(100, func() { _, _ = g.Hash(tc.email) })
			url := testing.AllocsPerRun(100, func() { _, _ = g.URL(tc.email) })
			t.Logf("Hash %.0f allocs, URL %.0f allocs", hash, url)
			if hash > tc.hash || url > tc.url {
				t.Errorf("allocation limits exceeded (Hash %.0f, URL %.0f)", tc.hash, tc.url)
			}
		})
	}
}
