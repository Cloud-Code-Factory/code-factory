package uses

// Kinds are every kind of use, for the tests.
func Kinds() []Kind {
	var all []Kind
	for k := Kind(1); k < kinds; k++ {
		all = append(all, k)
	}
	return all
}

// Unstated is what the kind's entry leaves out, "" when it says everything.
func Unstated(k Kind) string {
	switch e := entries[k]; {
	case e.what == "":
		return "what it is"
	case e.besideTest == unstated:
		return "whether it may run beside a capacity test"
	case e.keepsAwake == unstated:
		return "whether it keeps a Fly Sprite awake"
	}
	return ""
}
