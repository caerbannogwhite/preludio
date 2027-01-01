package preludiocore

import (
	"bytefeeder"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/caerbannogwhite/enchanter/meta"
)

type namedParameter struct {
	name        string
	defaultCode []byte
}

type compiledFunction struct {
	name       string
	positional []string
	named      []namedParameter
	body       []byte
	symbols    []string
}

// defineFunction records the definition and advances past its instructions.
// Keep the defining symbol table because each REPL input has its own indices.
func (vm *ByteEater) defineFunction(name string, code []byte) uint32 {
	if vm.__globalNamespace[name] != nil || slices.Contains(builtinNames, name) {
		vm.setPanicMode(fmt.Sprintf("'%s' is already defined", name))
		return 0
	}

	f := compiledFunction{name: name, symbols: vm.__symbolTable}
	seen := make(map[string]bool)
	const size = meta.PRELUDIO_INSTRUCTION_SIZE
	start := 0
	for i := 0; i+size <= len(code); i += size {
		switch meta.OPCODE(code[i]) {
		case bytefeeder.OpParameter:
			param := vm.__symbolTable[binary.BigEndian.Uint32(code[i+2:])]
			if seen[param] {
				vm.setPanicMode(fmt.Sprintf("%s: duplicate parameter '%s'", name, param))
				return 0
			}
			seen[param] = true
			if i == start {
				f.positional = append(f.positional, param)
			} else {
				f.named = append(f.named, namedParameter{param, slices.Clone(code[start:i])})
			}
			start = i + size

		case bytefeeder.OpEndFunction:
			f.body = slices.Clone(code[start:i])
			vm.__globalNamespace[name] = vm.newPInternTerm(UserDefinedFunction(f.call))
			return uint32(i + size)
		}
	}
	vm.setPanicMode(fmt.Sprintf("%s: unterminated function definition", name))
	return 0
}

func (f *compiledFunction) call(vm *ByteEater) {
	const maxCallDepth = 128
	if vm.__callDepth >= maxCallDepth {
		vm.setPanicMode(fmt.Sprintf("%s: maximum call depth exceeded", f.name))
		return
	}

	named := make(map[string]*__p_intern__, len(f.named))
	for _, p := range f.named {
		named[p.name] = nil
	}
	args, _, err := vm.GetFunctionParams(f.name, &named, false, true)
	if err != nil {
		vm.setPanicMode(fmt.Sprintf("%s: %s", f.name, err))
		return
	}
	if len(args) != len(f.positional) {
		vm.setPanicMode(fmt.Sprintf("%s: expected %d positional arguments, got %d", f.name, len(f.positional), len(args)))
		return
	}

	// Evaluate arguments in the caller, then give the body its own stack,
	// locals and dataframe context. Global bindings remain visible.
	frame := *vm
	frame.__callDepth++
	frame.__symbolTable = f.symbols
	frame.__locals = make(map[string]*__p_intern__)
	for i, name := range f.positional {
		frame.__locals[name] = args[i]
	}

	run := func(code []byte) *__p_intern__ {
		frame.__stack = nil
		frame.__currentResult = nil
		frame.__currentDataFrame = nil
		frame.__currentDataFrameNames = nil
		frame.RunPrqlInstructions(code, 0)
		vm.__output.Log = frame.__output.Log
		if frame.__panicMode {
			vm.__panicMode = true
			return nil
		}
		if frame.__currentResult == nil {
			vm.setPanicMode(fmt.Sprintf("%s: expected a return value", f.name))
		}
		return frame.__currentResult
	}

	for _, p := range f.named {
		value := named[p.name]
		if value == nil {
			value = run(p.defaultCode)
			if value == nil {
				return
			}
		}
		frame.__locals[p.name] = value
	}

	if result := run(f.body); result != nil {
		vm.stackPush(vm.newPInternTerm(result.getValue()))
		if result.isDataframe() {
			vm.setCurrentDataFrame()
		}
	}
}
