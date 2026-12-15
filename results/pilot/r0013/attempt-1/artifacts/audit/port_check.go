package main

import (
	"encoding/json"
	"fmt"

	"github.com/kitproj/kit/internal/types"
)

func main() {
	for _, input := range []string{`[65536]`, `[-1]`, `[65535]`} {
		var ports types.Ports
		err := json.Unmarshal([]byte(input), &ports)
		fmt.Printf("%s -> err=%v ports=%v\n", input, err, ports)
	}
}
