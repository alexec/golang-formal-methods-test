package main

import (
	"fmt"
	"github.com/kitproj/kit/internal/types"
)

func main() {
	for _, s := range []string{"abc:123", "123:abc", "65536:1", "1:65536", "123"} {
		var p types.Port
		err := p.Unstring(s)
		fmt.Printf("%q => port=%s err=%v\n", s, p.String(), err)
	}
}
