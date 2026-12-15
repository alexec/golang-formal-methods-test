package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type port struct{ container, host uint16 }

func (p *port) unstring(s string) error {
	parts := strings.Split(s, ":")
	container, err := strconv.ParseUint(parts[0], 10, 16)
	p.container = uint16(container)
	switch len(parts) {
	case 1:
		p.host = p.container
		return err
	case 2:
		host, err := strconv.ParseUint(parts[1], 10, 16)
		p.host = uint16(host)
		return err
	default:
		return fmt.Errorf("invalid port string %q", s)
	}
}

func main() {
	for _, s := range []string{"bad:123", "123:bad", "123", "65536"} {
		var p port
		err := p.unstring(s)
		fmt.Printf("Unstring(%q) => %#v, err=%v\n", s, p, err)
	}
	var i int
	err := json.Unmarshal([]byte(`65536`), &i)
	fmt.Printf("Ports JSON 65536 => cast=%d, err=%v\n", uint16(i), err)
}
