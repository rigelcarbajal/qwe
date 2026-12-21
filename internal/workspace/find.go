package workspace

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
)

// Find returns the project a reference points to: a number, a name or
// "space/name". It never guesses between several matches.
func (w *Workspace) Find(ref string, want State) (Project, error) {
	st, err := w.read()
	if err != nil {
		return Project{}, err
	}
	return st.find(ref, want)
}

func (st *state) find(ref string, want State) (Project, error) {
	match, err := st.matcher(ref)
	if err != nil {
		return Project{}, err
	}
	var found, other []Project
	for p := range st.projects() {
		switch {
		case !match(p):
		case p.State == want:
			found = append(found, p)
		default:
			other = append(other, p)
		}
	}
	switch {
	case len(found) > 0:
		return one(ref, found)
	case len(other) > 0 && want == Active:
		return Project{}, fail(ErrNotFound, "Run: qwe restore "+ref, "%s is archived", other[0].Name)
	case len(other) > 0:
		return Project{}, fail(ErrNotFound, "Run: qwe archive "+ref, "%s is not archived", other[0].Name)
	}
	hint := "See your projects: qwe ls -a"
	for _, s := range st.spaces {
		if !s.Available {
			hint = "The space " + s.Name + " is unavailable: " + s.Path
		}
	}
	return Project{}, fail(ErrNotFound, hint, "no project matches %q", ref)
}

func (st *state) matcher(ref string) (func(Project) bool, error) {
	if allDigits(ref) {
		number, err := strconv.Atoi(ref)
		return func(p Project) bool { return err == nil && p.Number == number }, nil
	}
	space, name, ok := strings.Cut(ref, "/")
	if !ok {
		return func(p Project) bool { return p.named(ref) }, nil
	}
	if name == "" {
		return nil, fail(ErrUsage, "", "%s is a space, not a project", ref)
	}
	s, err := st.space(space)
	if err != nil {
		return nil, err
	}
	return func(p Project) bool { return p.Space == s.Name && p.named(name) }, nil
}

func (p Project) named(name string) bool {
	return p.Name == name || p.State == Active && sameName(p.Path, name)
}

func one(ref string, found []Project) (Project, error) {
	if len(found) > 1 {
		return Project{}, &Error{
			Kind: ErrAmbiguous, Matches: found,
			Msg: strconv.Quote(ref) + " matches " + strconv.Itoa(len(found)) + " projects",
		}
	}
	return found[0], nil
}

// Locate returns the folder "go" leads to. Besides what Find accepts, ref may be
// a space or the start of a single project's name.
func (w *Workspace) Locate(ref string) (string, error) {
	st, err := w.read()
	if err != nil {
		return "", err
	}
	if name, ok := strings.CutSuffix(ref, "/"); ok {
		s, err := st.space(name)
		if err != nil {
			return "", err
		}
		if !s.Available {
			return "", unavailable(s)
		}
		return s.Path, nil
	}
	p, exact := st.find(ref, Active)
	if exact == nil {
		return p.Path, nil
	}
	var found []Project
	for p := range st.projects() {
		if p.State == Active && !allDigits(ref) && strings.HasPrefix(p.Name, ref) {
			found = append(found, p)
		}
	}
	if len(found) == 0 || errors.Is(exact, ErrAmbiguous) {
		return "", exact
	}
	p, err = one(ref, found)
	return p.Path, err
}

func (st *state) space(name string) (*Space, error) { return FindSpace(st.spaces, name) }

// FindSpace finds a space by name, with or without the trailing slash.
func FindSpace(spaces []*Space, name string) (*Space, error) {
	name = strings.TrimSuffix(name, "/")
	for _, s := range spaces {
		if s.Name == name {
			return s, nil
		}
	}
	for _, s := range spaces {
		if s.Name == filepath.Base(s.Path) && sameName(s.Path, name) {
			return s, nil
		}
	}
	return nil, fail(ErrNotFound, "See your spaces: qwe space ls", "no space is named %q", name)
}

// current returns the space that holds the working folder, or the default one.
// It is nil when there is neither.
func (st *state) current() *Space {
	for _, s := range st.spaces {
		if s.Available && within(s.Path, st.Cwd) {
			return s
		}
	}
	return st.fallback()
}

func (st *state) fallback() *Space {
	for _, s := range st.spaces {
		if s.Default {
			return s
		}
	}
	return nil
}

func unavailable(s *Space) error {
	return fail(ErrNotFound, "Check that its disk is connected", "the space %s is unavailable: %s", s.Name, s.Path)
}
