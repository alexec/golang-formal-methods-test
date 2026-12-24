package dag

// dag.go with Node = bool (Gobra has no type parameters). The recursive
// closures are named functions.
type DAG struct {
	Name     string
	Nodes    map[string]bool
	Children map[string][]string
	Parents  map[string][]string
}

// @ ensures acc(d.Nodes) && acc(d.Children) && acc(d.Parents)
func NewDAG(name string) (d DAG) {
	return DAG{
		Name:     name,
		Nodes:    make(map[string]bool),
		Children: make(map[string][]string),
		Parents:  make(map[string][]string),
	}
}

// @ requires acc(d, 1/2) && acc(d.Nodes)
// @ ensures  acc(d, 1/2) && acc(d.Nodes) && name elem domain(d.Nodes) && d.Nodes[name] == node
func (d *DAG) AddNode(name string, node bool) {
	d.Nodes[name] = node
}
