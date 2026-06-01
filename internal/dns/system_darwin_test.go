//go:build darwin

package dns

import (
	"reflect"
	"testing"
)

func TestParseDarwinSystemDNSServers(t *testing.T) {
	out := `
resolver #1
  nameserver[0] : 10.1.5.7
  nameserver[1] : 10.1.5.5
resolver #2
  nameserver[0] : 10.1.5.7
  nameserver[1] : 2001:db8::53
`

	got := parseDarwinSystemDNSServers(out)
	want := []string{"10.1.5.7", "10.1.5.5", "2001:db8::53"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseDarwinSystemDNSServers() = %v, want %v", got, want)
	}
}
