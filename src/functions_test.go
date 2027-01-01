package preludiocore

import (
	"reflect"
	"strings"
	"testing"
)

func TestFunctionDefinition(t *testing.T) {
	vm := new(ByteEater).InitVM()
	vm.RunSource("func addTwo a b -> a + b\n")
	if err := vm.getLastError(); err != "" {
		t.Fatal(err)
	}
	if vm.__globalNamespace["addTwo"] == nil {
		t.Fatal("addTwo was not registered")
	}
	if vm.__currentResult != nil || !vm.stackIsEmpty() {
		t.Fatal("defining a function executed its body")
	}
	vm.RunSource("addTwo! 1 2\n")
	if err := checkCurrentResult(vm, int64(3)); err != nil {
		t.Fatalf("%v: %s", err, vm.getLastError())
	}
}

func TestFunctionCall(t *testing.T) {
	for _, test := range []struct {
		name, source string
		want         int64
	}{
		{"same program", "func addTwo a b -> a + b\n\naddTwo! 1 2\n", 3},
		{"default", "func sum a b:2 c -> a + b + c\nsum! 1 3\n", 6},
		{"named", "func sum a b:2 c -> a + b + c\nsum! 1 3 b:4\n", 8},
		{"block", "func double a ->\n tmp := a + a\n ret tmp\n 99\nend\ndouble! 12\n", 24},
		{"block result", "func store n ->\n x := n\n y := x + 1\nend\nstore! 9", 10},
		{"skipped default", "func optional x n:(missing!) -> x + n\noptional! 2 n:3", 5},
		{"pipeline", "func scale x n:2 -> x * n\n(3 | scale! | scale! n:5)", 30},
	} {
		t.Run(test.name, func(t *testing.T) {
			vm := new(ByteEater).InitVM()
			vm.RunSource(test.source)
			if err := vm.getLastError(); err != "" {
				t.Fatal(err)
			}
			if err := checkCurrentResult(vm, test.want); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A call used as a list item or another call's argument must not take
// arguments from the enclosing expression.
func TestFunctionNestedCalls(t *testing.T) {
	vm := new(ByteEater).InitVM()
	vm.RunSource("func double x -> x * 2\nfunc plus a b -> a + b\n")
	vm.RunSource("plus! 1 double! 3")
	if err := checkCurrentResult(vm, int64(7)); err != nil {
		t.Errorf("%v: %s", err, vm.getLastError())
	}
	vm.RunSource("new! [A = [1,2], B = double! [3,4]]")
	if err := vm.getLastError(); err != "" || vm.__currentResult == nil {
		t.Fatalf("expected a dataframe: %s", err)
	}
	df, err := vm.__currentResult.getDataframe()
	if err != nil || !stringSliceEqual(df.Names(), []string{"A", "B"}) {
		t.Fatalf("wrong columns: %v (%v)", df, err)
	}
	if got := df.Col("B").Data(); !reflect.DeepEqual(got, []int64{6, 8}) {
		t.Fatalf("B = %v", got)
	}
}

func TestFunctionDataFramePipeline(t *testing.T) {
	vm := new(ByteEater).InitVM()
	vm.RunSource(`
        func scale x factor:2 -> x * factor
        func transform df -> (from! df | derive! [B = scale! A factor:4])
        (new! [A = [2,5]] | transform! | derive! [C = B + 1] | select! C)
    `)
	if err := vm.getLastError(); err != "" || vm.__currentResult == nil {
		t.Fatalf("expected a dataframe: %s", err)
	}
	df, err := vm.__currentResult.getDataframe()
	if err != nil || !stringSliceEqual(df.Names(), []string{"C"}) {
		t.Fatalf("wrong columns: %v (%v)", df, err)
	}
	if got := df.Col("C").Data(); !reflect.DeepEqual(got, []int64{9, 21}) {
		t.Fatalf("C = %v", got)
	}
}

func TestFunctionLocals(t *testing.T) {
	vm := new(ByteEater).InitVM()
	vm.RunSource(`
        global := 2
        func read -> global
        func local global step:(global + 1) ->
            tmp := read!
            tmp = tmp + step
            ret tmp
            unreachable!
        end
    `)
	for _, test := range []struct {
		source string
		want   int64
	}{
		{"local! 10", 13},
		{"local! 3 step:5", 7},
		{"local! 3", 6},
		{"global", 2},
	} {
		vm.RunSource(test.source)
		if err := checkCurrentResult(vm, test.want); err != nil {
			t.Errorf("%s: %v: %s", test.source, err, vm.getLastError())
		}
	}
	if vm.__globalNamespace["tmp"] != nil || vm.__globalNamespace["step"] != nil {
		t.Fatal("leaked a local variable or parameter")
	}
}

func TestFunctionErrors(t *testing.T) {
	for _, test := range []struct {
		source, message string
	}{
		{"func f a a -> a", "duplicate parameter"},
		{"func f x -> x\nf!", "expected 1 positional"},
		{"func f -> 42\nf! 1", "expected 0 positional"},
		{"func f x -> f! x\nf! 1", "maximum call depth"},
		{"func f x n:(missing!) -> n\nf! 2", "'missing' is not a builtin"},
		{"func f -> missing!\nf!", "'missing' is not a builtin"},
		{"func f ->\nend\nf!", "return value"},
		{"func double x -> x\nfunc double y -> y", "already defined"},
		{"func from a -> a", "already defined"},
		{"ret 42", "outside a function"},
	} {
		vm := new(ByteEater).InitVM()
		vm.RunSource(test.source + "\n")
		if got := vm.getLastError(); !strings.Contains(got, test.message) {
			t.Errorf("%s: expected %q in %q", test.source, test.message, got)
		}
		vm.RunSource("1 + 2")
		if err := checkCurrentResult(vm, int64(3)); err != nil {
			t.Errorf("after %q: %v", test.source, err)
		}
	}
}
