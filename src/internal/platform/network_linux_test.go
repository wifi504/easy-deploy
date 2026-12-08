package platform

import (
	"net"
	"testing"
)

func TestAddressInUseMatchesRealListenerCollision(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	other, err := net.Listen("tcp", listener.Addr().String())
	if err == nil {
		other.Close()
		t.Fatal("duplicate listener unexpectedly succeeded")
	}
	if !AddressInUse(err) {
		t.Fatalf("real socket collision was not recognized: %v", err)
	}
	if AddressInUse(&net.AddrError{Err: "invalid address", Addr: "bad"}) {
		t.Fatal("invalid addresses must not be treated as port collisions")
	}
}
