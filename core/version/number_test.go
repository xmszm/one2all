package version

import "testing"

func TestBase100Version(t *testing.T) {
	for _, p := range [][2]string{{"v0.8.5", "v0.8.6"}, {"v0.8.9", "v0.8.10"}, {"v0.8.99", "v0.9.0"}, {"v0.99.99", "v1.0.0"}, {"v9.99.99", "v10.0.0"}} {
		if Number(p[0])+1 != Number(p[1]) {
			t.Fatal(p)
		}
	}
	for _, s := range []string{"v0.0.100", "v0.100.0", "v0.08.01", "v-1.0.0", "1.0.0"} {
		if Number(s) != -1 {
			t.Fatal(s)
		}
	}
}
