//go:build linux

package dns

import (
	"reflect"
	"testing"
)

func TestParseResolvConfDNSServers(t *testing.T) {
	out := `
nameserver 10.1.5.7
nameserver 10.1.5.5 # backup
search example.test
nameserver 10.1.5.7
`

	got := parseResolvConfDNSServers(out)
	want := []string{"10.1.5.7", "10.1.5.5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseResolvConfDNSServers() = %v, want %v", got, want)
	}
}
