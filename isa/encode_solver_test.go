package isa

import (
	"errors"
	"testing"
)

func newTestSolver(ins Instruction) *solver {
	d := refusalDecoder(ins)
	return &solver{e: NewEncoder(d), ins: &d.isa.Instrs[0], best: -1}
}

// An operand whose encoding kind is unknown has an error table, and that
// table is the same object on every call for a known one.
func TestTableRefusesUnknownKindAndCaches(t *testing.T) {
	e := NewEncoder(refusalDecoder(Instruction{}))
	if got := e.table(&Operand{Kind: "zz", Bits: Bits{{0, 15}}}); got.err != ErrBadOperand {
		t.Errorf("unknown kind: err = %v", got.err)
	}
	op := &Operand{Kind: "n", Bits: Bits{{0, 15}}}
	if e.table(op) != e.table(op) {
		t.Error("the table of one operand kind is built once")
	}
}

func TestFitOperandRefusesUnknownKind(t *testing.T) {
	s := newTestSolver(Instruction{Sources: []Operand{{Kind: "zz", Bits: Bits{{0, 15}}}}})
	bits, v, found, err := s.fitOperand(&s.ins.Sources[0], Reg(0), false, 0)
	if err != ErrBadOperand || bits != nil || v != 0 || found {
		t.Errorf("bits %v v %d found %v err %v", bits, v, found, err)
	}
}

func TestOmitUnknownOperandKind(t *testing.T) {
	s := newTestSolver(Instruction{Sources: []Operand{{Kind: "zz", Bits: Bits{{0, 15}}}}})
	if bits, _, ok := s.omit(0, 0); ok || bits != nil {
		t.Errorf("bits %v ok %v", bits, ok)
	}
}

func TestFitEnumRefusals(t *testing.T) {
	s := newTestSolver(Instruction{})
	en := &s.e.d.isa.Enums[0]
	nib := Bits{{0, 3}}
	for _, c := range []struct {
		name  string
		a     Arg
		k     int
		val   uint64
		found bool
		err   error
	}{
		{"first", Mod("one"), 0, 1, true, nil},
		{"past-last", Mod("one"), 1, 0, false, nil},
		{"unknown-name", Mod("nope"), 0, 0, false, ErrUnsupportedModifier},
		{"unknown-number", Arg{Kind: KindNum, Name: "nope"}, 0, 0, false, ErrBadOperand},
		{"no-name", Arg{Kind: KindNum}, 0, 0, false, ErrBadOperand},
		{"blank", Blank(), 0, 0, false, ErrBadOperand},
		{"blank-named-like-a-value", Arg{Kind: KindBlank, Name: "one"}, 0, 0, false, ErrBadOperand},
	} {
		bits, v, found, err := s.fitEnum(en, nib, c.a, c.k)
		if !errors.Is(err, c.err) || (c.err == nil && err != nil) || v != c.val || found != c.found {
			t.Errorf("%s: v %d found %v err %v", c.name, v, found, err)
		}
		if c.found && bits == nil {
			t.Errorf("%s: no bits", c.name)
		}
		if !c.found && bits != nil {
			t.Errorf("%s: bits %v without a value", c.name, bits)
		}
	}
}

// What the listing leaves unprinted has one value: a second one is past the
// end, and the length modifier is not a field the listing prints.
func TestOmitHasOneValue(t *testing.T) {
	nib := Bits{{0, 3}}
	s := newTestSolver(Instruction{
		Immediates: []Immediate{{Name: "i", Kind: "k", Bits: nib}},
		Modifiers: []Modifier{
			{Name: "length", Kind: "int", Display: "len", Bits: Bits{{4, 4}}},
			{Name: "m", Kind: "int", Display: "sat", Bits: Bits{{5, 5}}},
		},
	})
	if bits, v, ok := s.omit(0, 0); !ok || bits == nil || v != 0 {
		t.Errorf("immediate: bits %v v %d ok %v", bits, v, ok)
	}
	if _, _, ok := s.omit(0, 1); ok {
		t.Error("immediate: a second omitted value")
	}
	if bits, v, ok := s.omit(1, 0); !ok || bits != nil || v != 0 {
		t.Errorf("length: bits %v v %d ok %v", bits, v, ok)
	}
	if _, _, ok := s.omit(1, 1); ok {
		t.Error("length: a second omitted value")
	}
	if bits, v, ok := s.omit(2, 0); !ok || bits == nil || v != 0 {
		t.Errorf("flag: bits %v v %d ok %v", bits, v, ok)
	}
	if _, _, ok := s.omit(2, 1); ok {
		t.Error("flag: a second omitted value")
	}
}

// An operand of a kind with no table is refused before the lookup that would
// allocate its key.
func TestFitOperandRefusalDoesNotAllocate(t *testing.T) {
	s := newTestSolver(Instruction{Sources: []Operand{{Kind: "zz", Bits: Bits{{0, 15}}}}})
	op, a := &s.ins.Sources[0], Reg(0)
	s.fitOperand(op, a, false, 0)
	if n := testing.AllocsPerRun(100, func() { s.fitOperand(op, a, false, 0) }); n != 0 {
		t.Errorf("%v allocs per refusal", n)
	}
}

// The search is bounded: past maxSolverSteps it gives up, at the bound it does not.
func TestSolverStepBound(t *testing.T) {
	s := newTestSolver(Instruction{})
	s.steps = maxSolverSteps - 1
	if _, ok := s.solve(0, 0, st{}); !ok || s.over {
		t.Errorf("at the bound: ok %v over %v", ok, s.over)
	}
	s = newTestSolver(Instruction{})
	s.steps = maxSolverSteps
	if _, ok := s.solve(0, 0, st{}); ok || !s.over {
		t.Errorf("past the bound: ok %v over %v", ok, s.over)
	}
}

// A search that runs past its bound is ErrNotEncodable, not a count or range error.
func TestEncodeSearchBoundIsARefusal(t *testing.T) {
	old := solverStepLimit
	solverStepLimit = 0
	defer func() { solverStepLimit = old }()
	d := refusalDecoder(Instruction{Dests: []Operand{{Kind: "n", Bits: Bits{{0, 15}}}}})
	_, err := NewEncoder(d).Encode(nil, "x", Blank())
	var ee *EncodeError
	if !errors.Is(err, ErrNotEncodable) || !errors.As(err, &ee) || ee.Index != -1 {
		t.Errorf("err = %v", err)
	}
}

// A number placed in an operand of an unknown kind is a bad operand, not a range error.
func TestFitOperandUnknownKindNumber(t *testing.T) {
	s := newTestSolver(Instruction{Sources: []Operand{{Kind: "zz", Bits: Bits{{0, 15}}}}})
	if _, _, _, err := s.fitOperand(&s.ins.Sources[0], Imm(1), false, 0); err != ErrBadOperand {
		t.Errorf("err = %v", err)
	}
}
