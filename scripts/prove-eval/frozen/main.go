// Command frozen is an offline stand-in for the CLI transport in an isolated
// public evaluation image. It cannot query a provider or access an oracle.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func lookup(request, fixture io.Reader) ([]byte, bool) {
	b, err := io.ReadAll(io.LimitReader(request, 65537))
	if err != nil || len(b) > 65536 || !json.Valid(b) {
		return nil, false
	}
	f, err := io.ReadAll(io.LimitReader(fixture, (256<<10)+1))
	var responses map[string]json.RawMessage
	if err != nil || len(f) > 256<<10 || json.Unmarshal(f, &responses) != nil || len(responses) > 3 {
		return nil, false
	}
	reply := responses[fmt.Sprintf("%x", sha256.Sum256(b))]
	var obj map[string][]string
	if len(reply) > 65536 || json.Unmarshal(reply, &obj) != nil || len(obj) != 1 || obj["calls"] == nil {
		return nil, false
	}
	return reply, true
}

func main() {
	f, err := os.Open("/opt/prove-replies.json")
	if err != nil {
		os.Exit(2)
	}
	reply, ok := lookup(os.Stdin, f)
	f.Close()
	if !ok {
		os.Exit(2)
	}
	if _, err = os.Stdout.Write(reply); err != nil {
		os.Exit(2)
	}
}
