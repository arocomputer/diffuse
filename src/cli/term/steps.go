package term

// Begin opens a connected group of terminal steps. Close it with End.
func (t *Term) Begin(command string) {
	if t.tty {
		t.Say("%s  %s %s", t.Dim("╭"), t.Bold("diffuse"), t.Code(command))
		t.Link()
	}
}

func (t *Term) Link() {
	if t.tty {
		t.Say("%s", t.Dim("│"))
	}
}

func (t *Term) Note(label string) {
	t.step("note", label, "")
	t.Link()
}

func (t *Term) End(label string) {
	if t.tty {
		t.Say("%s  %s", t.Dim("╰"), label)
	}
}
