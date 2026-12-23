package unstring

import (
	"errors"
	"strconv"
	"strings"
)

type Port struct {
	ContainerPort uint16
	HostPort      uint16
}

// port.go:42-60, with errors.New for fmt.Errorf (not in the stub)
// @ requires acc(p)
// @ ensures  acc(p)
func (p *Port) Unstring(s string) error {
	parts := strings.Split(s, ":")
	containerPort, err := strconv.ParseUint(parts[0], 10, 16)
	p.ContainerPort = uint16(containerPort)
	switch len(parts) {
	case 1:
		p.HostPort = p.ContainerPort
		return err
	case 2:
		if err != nil {
			return err
		}
		hostPort, err := strconv.ParseUint(parts[1], 10, 16)
		p.HostPort = uint16(hostPort)
		return err
	default:
		return errors.New("invalid port string")
	}
}
