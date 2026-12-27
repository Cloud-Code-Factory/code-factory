package workers

// Clause is something said of a machine, such as why it takes no job, with what it is about kept apart, so that it can be
// said on the machine's own line ("it is unreachable") and with its name ("mini is unreachable"). The zero Clause says
// nothing.
type Clause struct {
	about about
	rest  string
}

// about is what a Clause's words are about.
type about int

const (
	aboutElse about = iota // something else: the words are a sentence of their own
	aboutIt                // the machine
	aboutIts               // something of the machine's
)

// It is a Clause about the machine: rest follows "it" or its name.
func It(rest string) Clause { return Clause{aboutIt, rest} }

// Its is a Clause about something of the machine's: rest follows "its", or its name and 's.
func Its(rest string) Clause { return Clause{aboutIts, rest} }

// Says is a Clause about something else, a sentence of its own.
func Says(sentence string) Clause { return Clause{aboutElse, sentence} }

// String is the clause on the machine's own line; "" for the zero Clause.
func (c Clause) String() string {
	switch {
	case c.rest == "":
		return ""
	case c.about == aboutIt:
		return "it " + c.rest
	case c.about == aboutIts:
		return "its " + c.rest
	}
	return c.rest
}

// On is the clause with the machine named; "" for the zero Clause.
func (c Clause) On(name string) string {
	switch {
	case c.rest == "":
		return ""
	case c.about == aboutIt:
		return name + " " + c.rest
	case c.about == aboutIts:
		return name + "'s " + c.rest
	}
	return name + ": " + c.rest
}
