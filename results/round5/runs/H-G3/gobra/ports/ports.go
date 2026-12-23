package ports

type Port struct {
	ContainerPort uint16
	HostPort      uint16
}

// port.go:71
// @ ensures p.HostPort == 0 ==> r == p.ContainerPort
// @ ensures p.HostPort != 0 ==> r == p.HostPort
// @ decreases
func (p Port) GetHostPort() (r uint16) {
	if p.HostPort == 0 {
		return p.ContainerPort
	}
	return p.HostPort
}

// ports.go:31-35, after json.Unmarshal(data, &i) gave nil
// @ ensures int(q.ContainerPort) == i
func fromInt(i int) (q Port) {
	return Port{ContainerPort: uint16(i)}
}

// ports.go:31-35 with the range check that is missing
// @ requires 0 <= i && i <= 65535
// @ ensures int(q.ContainerPort) == i
func fromIntChecked(i int) (q Port) {
	return Port{ContainerPort: uint16(i)}
}

// run.go:333-334 prints port.HostPort; the port that listens is GetHostPort
// @ requires p.ContainerPort != 0
// @ ensures printed == (p.HostPort == 0 ? p.ContainerPort : p.HostPort)
func printedPort(p Port) (printed uint16) {
	return p.HostPort
}
