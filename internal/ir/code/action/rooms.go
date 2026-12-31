package action

import (
	"fmt"
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
)

// Rooms.
//
// A room holds the elements of a list or a tuple whose number an action expression knows before it makes the
// value: action.room makes it with exactly that many places, action.put and action.putItems fill the
// places in order, each once, and action.filled gives the elements to hull when every place is filled.
// verifyRooms proves the last from the structure of the function, so that no target checks it.

// roomSize is a number of elements as verifyRooms knows it: a constant, and the numbers of the elements of
// lists, by the local that holds the list or its elements and how often each is counted.
type roomSize struct {
	n     int64
	lists map[string]int
}

func (s *roomSize) add(list string) {
	if s.lists == nil {
		s.lists = map[string]int{}
	}
	s.lists[list]++
}

func (s *roomSize) equal(t *roomSize) bool { return s.n == t.n && maps.Equal(s.lists, t.lists) }

// roomChecker checks the rooms of one function.
type roomChecker struct {
	// defs holds the statement that defines each local that the function assigns once, and writes how often
	// it assigns each.
	defs   map[string]*code.Let
	writes map[string]int
	// uses is how often the function reads each local.
	uses map[string]int
}

// verifyRooms checks the rooms of the function f. Each is the value of a local of its own, assigned
// once, whose size is a sum of constants, of seq.len of the elements of a list and of action.count of a
// list. The statements of the block after it fill it: a call of action.put fills one place, a call of
// action.putItems those of the elements it is given, and a loop over the elements of a list whose body
// calls action.put once, on every way to its end, those of the elements of the list. When their sum is
// the size, a call of action.filled takes the elements, for the one hull that reads them. Nothing else
// reads a room.
func verifyRooms(f *code.Func) error {
	rooms := false
	c := &roomChecker{defs: map[string]*code.Let{}, writes: map[string]int{}, uses: map[string]int{}}
	for _, p := range f.Params {
		c.writes[p.Name]++
	}
	code.Walk(f.Body, func(st code.Stmt) {
		switch st := st.(type) {
		case *code.Let:
			for _, n := range st.Names {
				c.writes[n]++
				c.defs[n] = st
			}
		case *code.Set:
			for _, p := range st.Dst {
				if !p.Reg {
					c.writes[p.Name]++
				}
			}
		}
	}, func(e code.Expr) {
		switch e := e.(type) {
		case *code.Local:
			c.uses[e.Name]++
		case *code.Call:
			switch e.Callee {
			case OpActionRoom, OpActionPut, OpActionPutItems, OpActionFilled:
				rooms = true
			}
		}
	})
	if !rooms {
		return nil
	}
	// checked counts the calls of the operations of rooms that the checks of the rooms cover: a call that
	// none covers is one of a room that the function does not make so.
	checked := 0
	var blocks func(b *code.Block) error
	blocks = func(b *code.Block) error {
		for i, st := range b.Stmts {
			if let, ok := st.(*code.Let); ok && callee(let.Value) == OpActionRoom {
				n, err := c.room(let, b.Stmts[i+1:])
				if err != nil {
					return err
				}
				checked += n
			}
			for _, in := range nested(st) {
				if err := blocks(in); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := blocks(f.Body); err != nil {
		return err
	}
	calls := 0
	code.Walk(f.Body, nil, func(e code.Expr) {
		switch callee(e) {
		case OpActionRoom, OpActionPut, OpActionPutItems, OpActionFilled:
			calls++
		}
	})
	if calls != checked {
		return fmt.Errorf("%d operations of a room outside the statements that fill it", calls-checked)
	}
	return nil
}

// room checks the room that let makes, which the statements after fill, and returns the number of the
// calls of the operations of rooms that it covers.
func (c *roomChecker) room(let *code.Let, after []code.Stmt) (int, error) {
	name := let.Names[0]
	if c.writes[name] != 1 {
		return 0, fmt.Errorf("room %s: the local is assigned %d times", name, c.writes[name])
	}
	var size, filled roomSize
	if err := c.size(let.Value.(*code.Call).Args[0], &size); err != nil {
		return 0, fmt.Errorf("room %s: %w", name, err)
	}
	calls := 1
	for i, st := range after {
		switch st := st.(type) {
		case *code.Do:
			if !takes(st.Call, name) {
				break
			}
			switch st.Call.Callee {
			case OpActionPut:
				filled.n++
			case OpActionPutItems:
				list, ok := c.elements(st.Call.Args[1])
				if !ok {
					return 0, fmt.Errorf("room %s: it is given elements that are not those of a list", name)
				}
				filled.add(list)
			}
			calls++
		case *code.Loop:
			puts, err := c.puts(st, name)
			if err != nil {
				return 0, fmt.Errorf("room %s: %w", name, err)
			}
			if puts == 0 {
				break
			}
			if i == 0 {
				return 0, fmt.Errorf("room %s: a loop without its index fills it", name)
			}
			list, ok := c.over(after[i-1], st)
			if !ok {
				return 0, fmt.Errorf("room %s: a loop that is not over the elements of a list fills it", name)
			}
			filled.add(list)
			calls++
		case *code.Let:
			if callee(st.Value) != OpActionFilled || !takes(st.Value.(*code.Call), name) {
				break
			}
			if !filled.equal(&size) {
				return 0, fmt.Errorf("room %s: it is taken when not every place, or more, is filled", name)
			}
			calls++
			if c.uses[name] != calls-1 {
				return 0, fmt.Errorf("room %s: another statement reads it", name)
			}
			return calls, c.taken(st.Names[0], after)
		}
	}
	return 0, fmt.Errorf("room %s: its elements are not taken", name)
}

// size adds to s the number of elements that e gives.
func (c *roomChecker) size(e code.Expr, s *roomSize) error {
	switch e := e.(type) {
	case *code.Const:
		if n, ok := e.Value.(int64); ok && n >= 0 {
			s.n += n
			return nil
		}
	case *code.Binary:
		if e.Op == "+" {
			if err := c.size(e.X, s); err != nil {
				return err
			}
			return c.size(e.Y, s)
		}
	case *code.Call:
		switch e.Callee {
		case "seq.len":
			if list, ok := c.elements(e.Args[0]); ok {
				s.add(list)
				return nil
			}
		case OpActionCount:
			if list, ok := c.once(e.Args[0]); ok {
				s.add(list)
				return nil
			}
		}
	}
	return fmt.Errorf("its size is not a sum of constants and of the numbers of the elements of lists")
}

// once returns the name of the local that e reads, if the function assigns it once.
func (c *roomChecker) once(e code.Expr) (string, bool) {
	l, ok := e.(*code.Local)
	if !ok || c.writes[l.Name] != 1 {
		return "", false
	}
	return l.Name, true
}

// elements returns the local of the list whose elements e reads: that of the list that items was given for
// the local e, or e itself where the list is not a local.
func (c *roomChecker) elements(e code.Expr) (string, bool) {
	name, ok := c.once(e)
	if !ok {
		return "", false
	}
	let := c.defs[name]
	if let == nil || callee(let.Value) != "items" || let.Names[0] != name {
		return "", false
	}
	if list, ok := c.once(let.Value.(*code.Call).Args[1]); ok {
		return list, true
	}
	return name, true
}

// puts returns the number of the calls of action.put for the room name in the body of the loop l, which
// must be at most one, a statement of the body itself, and reached on every way to the end of the body.
func (c *roomChecker) puts(l *code.Loop, name string) (int, error) {
	n := 0
	code.Walk(l.Body, nil, func(e code.Expr) {
		if x, ok := e.(*code.Local); ok && x.Name == name {
			n++
		}
	})
	if n == 0 {
		return 0, nil
	}
	direct := 0
	for _, st := range l.Body.Stmts {
		if do, ok := st.(*code.Do); ok && do.Call.Callee == OpActionPut && takes(do.Call, name) {
			direct++
		}
	}
	if n != 1 || direct != 1 {
		return 0, fmt.Errorf("a loop fills it with other than one put in each step")
	}
	// A jump that stays in a statement of the body goes to a label of the body.
	var labels []string
	code.Walk(l.Body, func(st code.Stmt) {
		switch st := st.(type) {
		case *code.Block:
			labels = append(labels, st.Label)
		case *code.Loop:
			labels = append(labels, st.Label)
		}
	}, nil)
	leaves := false
	code.Walk(l.Body, func(st code.Stmt) {
		to, jump := "", true
		switch st := st.(type) {
		case *code.Exit:
			to = st.Label
		case *code.Break:
			to = st.Label
		case *code.Continue:
			to = st.Label
		default:
			jump = false
		}
		leaves = leaves || jump && !slices.Contains(labels, to)
	}, nil)
	if leaves {
		return 0, fmt.Errorf("a step of the loop that fills it can end before its put")
	}
	return 1, nil
}

// over returns the list that the loop l counts: l runs its body for each index from 0 to the number of the
// elements of the list, in a local that the statement start before it sets to 0 and only l assigns besides.
func (c *roomChecker) over(start code.Stmt, l *code.Loop) (string, bool) {
	cond, ok := l.Cond.(*code.Binary)
	if !ok || cond.Op != "<" || l.Init != nil || l.Post == nil || callee(cond.Y) != "seq.len" {
		return "", false
	}
	i, ok := cond.X.(*code.Local)
	if !ok || c.writes[i.Name] != 2 || len(l.Post.Dst) != 1 || l.Post.Dst[0] != (code.Place{Name: i.Name}) || len(l.Post.Values) != 1 {
		return "", false
	}
	let, ok := start.(*code.Let)
	if !ok || let.Names[0] != i.Name || !isInt(let.Value, 0) {
		return "", false
	}
	step, ok := l.Post.Values[0].(*code.Binary)
	if !ok || step.Op != "+" || !isInt(step.Y, 1) {
		return "", false
	}
	if x, ok := step.X.(*code.Local); !ok || x.Name != i.Name {
		return "", false
	}
	return c.elements(cond.Y.(*code.Call).Args[0])
}

// taken checks that one hull of the statements after takes over the elements in the local kids, and nothing
// else reads them.
func (c *roomChecker) taken(kids string, after []code.Stmt) error {
	hulls := 0
	for _, st := range after {
		let, ok := st.(*code.Let)
		if ok && callee(let.Value) == "hull" && takesAt(let.Value.(*code.Call), 2, kids) {
			hulls++
		}
	}
	if hulls != 1 || c.uses[kids] != 1 || c.writes[kids] != 1 {
		return fmt.Errorf("the elements %s of a room are not taken by one hull alone", kids)
	}
	return nil
}

// callee returns the name of the operation or the function that e calls, or "" if e is no such call.
func callee(e code.Expr) string {
	if c, ok := e.(*code.Call); ok {
		return c.Callee
	}
	return ""
}

// takes reports whether the first argument of c is the local name.
func takes(c *code.Call, name string) bool { return takesAt(c, 0, name) }

func takesAt(c *code.Call, i int, name string) bool {
	if i >= len(c.Args) {
		return false
	}
	l, ok := c.Args[i].(*code.Local)
	return ok && l.Name == name
}

func isInt(e code.Expr, n int64) bool {
	c, ok := e.(*code.Const)
	return ok && c.Value == any(n)
}

// nested returns the blocks of the statement st.
func nested(st code.Stmt) []*code.Block {
	switch st := st.(type) {
	case *code.Block:
		return []*code.Block{st}
	case *code.Loop:
		return []*code.Block{st.Body}
	case *code.If:
		if st.Else != nil {
			return []*code.Block{st.Then, st.Else}
		}
		return []*code.Block{st.Then}
	case *code.Protect:
		return []*code.Block{st.Body, st.Finally}
	}
	return nil
}
