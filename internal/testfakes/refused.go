package testfakes

import (
	"fmt"
	"net"
	"strconv"
)

// TB is the part of testing.TB the refused address needs (testfakes is
// also built into the fake-mode binary, so it doesn't import testing).
type TB interface {
	Helper()
	Fatal(args ...any)
	Cleanup(func())
}

// RefusedAddr is a 127.0.0.1 host:port where nothing answers, and nothing
// can start answering, for the rest of the test: a dial is refused at
// once, whatever the operating system calls it.
//
// A server or listener closed for its address doesn't do this: its port
// is free again, and the next server opened (in this test, another test or
// another process) can be given it. In CI the import plan's Sonarr fake got
// the port an absent Lidarr had been pointed at, so Lidarr's snapshot
// showed Sonarr's address (v0.4.4, step 4). Here the port stays bound,
// without listening, until the test ends: the system never hands it out,
// and a connection to it is refused.
func RefusedAddr(t TB) string {
	t.Helper()
	port, release, err := holdPort()
	if err != nil {
		t.Fatal(fmt.Errorf("hold a port for a refused address: %w", err))
	}
	t.Cleanup(release)
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// RefusedURL is RefusedAddr as an http:// address.
func RefusedURL(t TB) string {
	t.Helper()
	return "http://" + RefusedAddr(t)
}
