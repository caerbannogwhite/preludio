package bytefeeder

import (
	"encoding/binary"
	"fmt"
	"strings"

	antlr "github.com/antlr/antlr4/runtime/Go/antlr/v4"
	"github.com/caerbannogwhite/enchanter/meta"
)

func CompileSource(source string) ([]byte, []meta.LogEnty, error) {
	inputStream := antlr.NewInputStream(source)

	lexer := NewpreludioLexer(inputStream)
	tokStream := antlr.NewCommonTokenStream(lexer, 0)
	parser := NewpreludioParser(tokStream)

	compiler := new(ByteFeeder)
	antlr.ParseTreeWalkerDefault.Walk(compiler, parser.Program())

	return compiler.GetBytecode()
}

func CompileFile(path string) ([]byte, []meta.LogEnty, error) {
	fileStream, err := antlr.NewFileStream(path)
	if err != nil {
		panic(err)
	}

	lexer := NewpreludioLexer(fileStream)
	tokStream := antlr.NewCommonTokenStream(lexer, 0)
	parser := NewpreludioParser(tokStream)

	compiler := new(ByteFeeder)
	antlr.ParseTreeWalkerDefault.Walk(compiler, parser.Program())

	return compiler.GetBytecode()
}

type SymbolTable []string

func (t *SymbolTable) Add(symbol string) int {
	pos := -1
	for idx, s := range *t {
		if s == symbol {
			pos = idx
			break
		}
	}

	if pos == -1 {
		pos = len(*t)
		*t = append(*t, symbol)
	}

	return pos
}

func (t *SymbolTable) IndexOf(symbol string) int {
	for idx, s := range *t {
		if s == symbol {
			return idx
		}
	}
	return -1
}

type ByteFeeder struct {
	*BasepreludioParserListener

	verbose         bool
	err             error
	lastInstruction meta.OPCODE

	symbolTable  SymbolTable
	instructions []byte
	logs         []meta.LogEnty
}

func (bf *ByteFeeder) Init() *ByteFeeder {
	bf.instructions = make([]byte, 0)
	bf.symbolTable = make([]string, 0)
	bf.logs = make([]meta.LogEnty, 0)

	return bf
}

func (bf *ByteFeeder) SetVerbose(flag bool) *ByteFeeder {
	bf.verbose = flag
	return bf
}

func (bf *ByteFeeder) AppendInstruction(opcode meta.OPCODE, param1 meta.PARAM1, param2 int) {
	bf.lastInstruction = opcode

	bf.instructions = append(bf.instructions, byte(opcode))
	bf.instructions = append(bf.instructions, byte(param1))
	bf.instructions = binary.BigEndian.AppendUint32(bf.instructions, uint32(param2))
}

func (bf *ByteFeeder) RemoveLastInstruction() {
	bf.instructions = bf.instructions[:len(bf.instructions)-meta.PRELUDIO_INSTRUCTION_SIZE]
	bf.lastInstruction = meta.OPCODE(bf.instructions[len(bf.instructions)-meta.PRELUDIO_INSTRUCTION_SIZE])
}

func (bf *ByteFeeder) GetBytecode() ([]byte, []meta.LogEnty, error) {

	// incipit: 4 bytes mark, 4 empty bytes
	// and the number of elements in the symbol table
	bytecode := []byte{
		0x11, 0x01, 0x19, 0x93,
	}

	bytecode = binary.BigEndian.AppendUint32(bytecode, uint32(len(bf.symbolTable)))

	for _, symbol := range bf.symbolTable {
		enc := []byte(symbol)
		bytecode = binary.BigEndian.AppendUint32(bytecode, uint32(len(enc)))
		bytecode = append(bytecode, enc...)
	}

	if bf.err == nil {
		bf.logs = append(bf.logs, meta.LogEnty{
			LogType: meta.LOG_DEBUG,
			Level:   5,
			Message: "Bytecode generated successfully"})
	}

	return append(bytecode, bf.instructions...), bf.logs, bf.err
}

func (bf *ByteFeeder) VisitTerminal(node antlr.TerminalNode) {}

// VisitErrorNode is called when an error node is visited.
func (bf *ByteFeeder) VisitErrorNode(node antlr.ErrorNode) {
	bf.err = fmt.Errorf("error node: %s", node.GetText())
}

// EnterEveryRule is called when any rule is entered.
func (bf *ByteFeeder) EnterEveryRule(ctx antlr.ParserRuleContext) {}

// ExitEveryRule is called when any rule is exited.
func (bf *ByteFeeder) ExitEveryRule(ctx antlr.ParserRuleContext) {}

// EnterNl is called when production nl is entered.
// func (bf *ByteFeeder) EnterNl(ctx *NlContext) {}

// // ExitNl is called when production nl is exited.
// func (bf *ByteFeeder) ExitNl(ctx *NlContext) {}

// EnterProgram is called when production program is entered.
func (bf *ByteFeeder) EnterProgram(ctx *ProgramContext) {}

// ExitProgram is called when production program is exited.
func (bf *ByteFeeder) ExitProgram(ctx *ProgramContext) {}

// // EnterProgramIntro is called when production programIntro is entered.
// func (bf *ByteFeeder) EnterProgramIntro(ctx *ProgramIntroContext) {}

// // ExitProgramIntro is called when production programIntro is exited.
// func (bf *ByteFeeder) ExitProgramIntro(ctx *ProgramIntroContext) {}

// Function definitions use the high end of the opcode space. The shared
// enchanter opcodes start at zero and reserve 255 for NO_OP.
const (
	OpFunction meta.OPCODE = 254 - iota
	OpParameter
	OpEndFunction
	OpReturn
)

// A definition consists of zero or more (default expression, parameter)
// pairs followed by the body. Plain positional parameters have no default.
// Both defaults and single-expression bodies run as ordinary statements.
func (bf *ByteFeeder) ExitFuncDefName(ctx *FuncDefNameContext) {
	bf.AppendInstruction(OpFunction, 0, bf.symbolTable.Add(ctx.GetStart().GetText()))
}

func (bf *ByteFeeder) EnterFuncDefParam(ctx *FuncDefParamContext) {
	if ctx.NamedArg() != nil {
		bf.AppendInstruction(meta.OP_START_STMT, 0, 0)
	}
}

func (bf *ByteFeeder) ExitFuncDefParam(ctx *FuncDefParamContext) {
	if ctx.NamedArg() != nil {
		bf.AppendInstruction(meta.OP_END_STMT, 0, 0)
	}
	bf.AppendInstruction(OpParameter, 0, bf.symbolTable.Add(ctx.GetStart().GetText()))
}

func (bf *ByteFeeder) EnterExprCall(ctx *ExprCallContext) {
	if _, singleExpressionBody := ctx.GetParent().(*FuncDefContext); singleExpressionBody {
		bf.AppendInstruction(meta.OP_START_STMT, 0, 0)
	}
}

func (bf *ByteFeeder) ExitFuncDef(ctx *FuncDefContext) {
	if ctx.ExprCall() != nil {
		bf.AppendInstruction(meta.OP_END_STMT, 0, 0)
	}
	bf.AppendInstruction(OpEndFunction, 0, 0)
}

// // EnterTypeDef is called when production typeDef is entered.
// func (bf *ByteFeeder) EnterTypeDef(ctx *TypeDefContext) {}

// // ExitTypeDef is called when production typeDef is exited.
// func (bf *ByteFeeder) ExitTypeDef(ctx *TypeDefContext) {}

// // EnterTypeTerm is called when production typeTerm is entered.
// func (bf *ByteFeeder) EnterTypeTerm(ctx *TypeTermContext) {}

// // ExitTypeTerm is called when production typeTerm is exited.
// func (bf *ByteFeeder) ExitTypeTerm(ctx *TypeTermContext) {}

// // EnterStmt is called when production stmt is entered.
func (bf *ByteFeeder) EnterStmt(ctx *StmtContext) {
	bf.AppendInstruction(meta.OP_START_STMT, 0, 0)
}

// // ExitStmt is called when production stmt is exited.
func (bf *ByteFeeder) ExitStmt(ctx *StmtContext) {
	bf.AppendInstruction(meta.OP_END_STMT, 0, 0)
	if ctx.RetStmt() != nil {
		bf.AppendInstruction(OpReturn, 0, 0)
	}
}

// EnterVarAssignStmt is called when production assignStmt is entered.
func (bf *ByteFeeder) EnterVarAssignStmt(ctx *VarAssignStmtContext) {}

// ExitVarAssignStmt is called when production assignStmt is exited.
func (bf *ByteFeeder) ExitVarAssignStmt(ctx *VarAssignStmtContext) {
	pos := bf.symbolTable.Add(ctx.IDENT().GetSymbol().GetText())
	bf.AppendInstruction(meta.OP_VAR_ASSIGN, 0, pos)
}

// EnterVarDefStmt is called when production varDeclStmt is entered.
func (bf *ByteFeeder) EnterVarDeclStmt(ctx *VarDeclStmtContext) {}

// ExitVarDeclStmt is called when production varDeclStmt is exited.
func (bf *ByteFeeder) ExitVarDeclStmt(ctx *VarDeclStmtContext) {
	pos := bf.symbolTable.Add(ctx.IDENT().GetSymbol().GetText())
	bf.AppendInstruction(meta.OP_VAR_DECL, 0, pos)
}

// EnterIfElseStmt is called when production ifElseStmt is entered.
func (bf *ByteFeeder) EnterIfElseStmt(ctx *IfElseStmtContext) {}

// ExitIfElseStmt is called when production ifElseStmt is exited.
func (bf *ByteFeeder) ExitIfElseStmt(ctx *IfElseStmtContext) {}

// EnterForStmt is called when production forStmt is entered.
func (bf *ByteFeeder) EnterForStmt(ctx *ForStmtContext) {}

// ExitForStmt is called when production forStmt is exited.
func (bf *ByteFeeder) ExitForStmt(ctx *ForStmtContext) {}

// EnterHelpStmt is called when production helpStmt is entered.
func (bf *ByteFeeder) EnterHelpStmt(ctx *HelpStmtContext) {}

// ExitHelpStmt is called when production helpStmt is exited.
func (bf *ByteFeeder) ExitHelpStmt(ctx *HelpStmtContext) {
	bf.AppendInstruction(meta.OP_HELP, 0, bf.symbolTable.Add(ctx.IDENT().GetSymbol().GetText()))
}

// EnterPipeline is called when production pipeline is entered.
func (bf *ByteFeeder) EnterPipeline(ctx *PipelineContext) {
	bf.AppendInstruction(meta.OP_START_PIPELINE, 0, 0)
}

// ExitPipeline is called when production pipeline is exited.
func (bf *ByteFeeder) ExitPipeline(ctx *PipelineContext) {
	bf.AppendInstruction(meta.OP_END_PIPELINE, 0, 0)
}

// EnterInlinePipeline is called when production inlinePipeline is entered.
func (bf *ByteFeeder) EnterInlinePipeline(ctx *InlinePipelineContext) {
	bf.AppendInstruction(meta.OP_START_PIPELINE, 0, 0)
}

// ExitInlinePipeline is called when production inlinePipeline is exited.
func (bf *ByteFeeder) ExitInlinePipeline(ctx *InlinePipelineContext) {
	bf.AppendInstruction(meta.OP_END_PIPELINE, 0, 0)
}

// Arguments are popped up to the nearest frame. Give a nested call the
// same boundary as a parenthesised pipeline, leaving earlier arguments
// and list items for the caller. Pipeline steps still take the prior result.
func nestedCall(ctx *FuncCallContext) bool {
	expr, ok := ctx.GetParent().(*ExprCallContext)
	if !ok {
		return false
	}
	switch expr.GetParent().(type) {
	case *FuncCallParamContext, *NamedArgContext, *ListContext, *AssignContext, *MultiAssignContext:
		return true
	}
	return false
}

// EnterFuncCall is called when production funcCall is entered.
func (bf *ByteFeeder) EnterFuncCall(ctx *FuncCallContext) {
	if nestedCall(ctx) {
		bf.AppendInstruction(meta.OP_START_PIPELINE, 0, 0)
	}
	bf.AppendInstruction(meta.OP_START_FUNC_CALL, 0, 0)
}

// ExitFuncCall is called when production funcCall is exited.
func (bf *ByteFeeder) ExitFuncCall(ctx *FuncCallContext) {
	bf.AppendInstruction(meta.OP_MAKE_FUNC_CALL, 0, bf.symbolTable.Add(ctx.IDENT().GetSymbol().GetText()))
	if nestedCall(ctx) {
		bf.AppendInstruction(meta.OP_END_PIPELINE, 0, 0)
	}
}

// EnterFuncCallParam is called when production funcCallParam is entered.
func (bf *ByteFeeder) EnterFuncCallParam(ctx *FuncCallParamContext) {}

// ExitFuncCallParam is called when production funcCallParam is exited.
func (bf *ByteFeeder) ExitFuncCallParam(ctx *FuncCallParamContext) {
	bf.AppendInstruction(meta.OP_END_CHUNCK, 0, 0)
}

// EnterNamedArg is called when production namedArg is entered.
func (bf *ByteFeeder) EnterNamedArg(ctx *NamedArgContext) {}

// ExitNamedArg is called when production namedArg is exited.
func (bf *ByteFeeder) ExitNamedArg(ctx *NamedArgContext) {
	if _, isDefault := ctx.GetParent().(*FuncDefParamContext); isDefault {
		return
	}
	pos := bf.symbolTable.Add(ctx.IDENT().GetSymbol().GetText())
	bf.AppendInstruction(meta.OP_PUSH_NAMED_PARAM, 0, pos)
}

// EnterAssign is called when production assign is entered.
func (bf *ByteFeeder) EnterAssign(ctx *AssignContext) {}

// ExitAssign is called when production assign is exited.
func (bf *ByteFeeder) ExitAssign(ctx *AssignContext) {
	// identName := ctx.IDENT().GetSymbol().GetText()
	pos := bf.symbolTable.Add(ctx.IDENT().GetSymbol().GetText())
	bf.AppendInstruction(meta.OP_PUSH_ASSIGN_IDENT, 0, pos)
}

// EnterMultiAssign is called when production multiAssign is entered.
func (bf *ByteFeeder) EnterMultiAssign(ctx *MultiAssignContext) {}

// ExitMultiAssign is called when production multiAssign is exited.
func (bf *ByteFeeder) ExitMultiAssign(ctx *MultiAssignContext) {}

// EnterExpr is called when production expr is entered.
func (bf *ByteFeeder) EnterExpr(ctx *ExprContext) {}

// ExitExpr is called when production expr is exited.
func (bf *ByteFeeder) ExitExpr(ctx *ExprContext) {
	// operation or nested expression
	switch ctx.GetChildCount() {

	// UNARY OPERATIONS
	case 2:
		// Only a real operator token can start a 2-child expr. A nested rule
		// context (or an error node produced by a failed parse) has no
		// operation to emit, and must not be asserted to a token.
		unaryOp, isTok := ctx.GetChild(0).GetPayload().(*antlr.CommonToken)
		if !isTok {
			return
		}
		switch unaryOp.GetText() {
		case meta.SYMBOL_REV:
			bf.AppendInstruction(meta.OP_UNARY_REV, 0, 0)

		case meta.SYMBOL_UNARY_SUB:
			if bf.lastInstruction == meta.OP_UNARY_SUB {
				bf.RemoveLastInstruction()
				return
			}
			bf.AppendInstruction(meta.OP_UNARY_SUB, 0, 0)

		case meta.SYMBOL_UNARY_ADD:
			if bf.lastInstruction == meta.OP_UNARY_ADD {
				return
			}
			bf.AppendInstruction(meta.OP_UNARY_ADD, 0, 0)

		case meta.SYMBOL_UNARY_NOT:
			bf.AppendInstruction(meta.OP_UNARY_NOT, 0, 0)
		}

	// BINARY OPERATIONS
	case 3:
		// The middle child is the operator for every binary alternative, but
		// not for 'LPAREN expr RPAREN', where it is the inner expression (whose
		// own instructions have already been emitted) - and not for error nodes.
		binaryOp, isTok := ctx.GetChild(1).GetPayload().(*antlr.CommonToken)
		if !isTok {
			return
		}
		switch binaryOp.GetText() {
		case meta.SYMBOL_INDEXING:
			bf.AppendInstruction(meta.OP_INDEXING, 0, 0)

		case meta.SYMBOL_IN:
			bf.AppendInstruction(meta.OP_BINARY_IN, 0, 0)

		case meta.SYMBOL_BINARY_MUL:
			bf.AppendInstruction(meta.OP_BINARY_MUL, 0, 0)

		case meta.SYMBOL_BINARY_DIV:
			bf.AppendInstruction(meta.OP_BINARY_DIV, 0, 0)

		case meta.SYMBOL_BINARY_MOD:
			bf.AppendInstruction(meta.OP_BINARY_MOD, 0, 0)

		case meta.SYMBOL_BINARY_EXP:
			bf.AppendInstruction(meta.OP_BINARY_EXP, 0, 0)

		case meta.SYMBOL_BINARY_ADD:
			bf.AppendInstruction(meta.OP_BINARY_ADD, 0, 0)

		case meta.SYMBOL_BINARY_SUB:
			bf.AppendInstruction(meta.OP_BINARY_SUB, 0, 0)

		case meta.SYMBOL_BINARY_EQ:
			bf.AppendInstruction(meta.OP_BINARY_EQ, 0, 0)

		case meta.SYMBOL_BINARY_NE:
			bf.AppendInstruction(meta.OP_BINARY_NE, 0, 0)

		case meta.SYMBOL_BINARY_GE:
			bf.AppendInstruction(meta.OP_BINARY_GE, 0, 0)

		case meta.SYMBOL_BINARY_LE:
			bf.AppendInstruction(meta.OP_BINARY_LE, 0, 0)

		case meta.SYMBOL_BINARY_GT:
			bf.AppendInstruction(meta.OP_BINARY_GT, 0, 0)

		case meta.SYMBOL_BINARY_LT:
			bf.AppendInstruction(meta.OP_BINARY_LT, 0, 0)

		case meta.SYMBOL_BINARY_AND:
			bf.AppendInstruction(meta.OP_BINARY_AND, 0, 0)

		case meta.SYMBOL_BINARY_OR:
			bf.AppendInstruction(meta.OP_BINARY_OR, 0, 0)

		case meta.SYMBOL_BINARY_MODEL:
			bf.AppendInstruction(meta.OP_BINARY_MODEL, 0, 0)

		case meta.SYMBOL_BINARY_COALESCE:
			bf.AppendInstruction(meta.OP_BINARY_COALESCE, 0, 0)
		}
	}
}

// EnterLiteral is called when production literal is entered.
func (bf *ByteFeeder) EnterLiteral(ctx *LiteralContext) {}

// ExitLiteral is called when production literal is exited.
func (bf *ByteFeeder) ExitLiteral(ctx *LiteralContext) {
	// IDENT
	if ctx.IDENT() != nil {
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_SYMBOL,
			bf.symbolTable.Add(
				ctx.IDENT().GetSymbol().GetText()))
	} else

	// NULL
	if ctx.NA() != nil {
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_NULL, 0)
	} else

	// BOOLEAN
	if ctx.BOOLEAN_LIT() != nil {
		if ctx.BOOLEAN_LIT().GetSymbol().GetText() == meta.SYMBOL_TRUE {
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_BOOLEAN, 1)
		} else {
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_BOOLEAN, 0)
		}
	} else

	// INTEGER
	if ctx.INTEGER_LIT() != nil {
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_INTEGER,
			bf.symbolTable.Add(
				ctx.INTEGER_LIT().GetSymbol().GetText()))
	} else

	// RANGE
	if ctx.RANGE_LIT() != nil {
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_RANGE,
			bf.symbolTable.Add(
				ctx.RANGE_LIT().GetSymbol().GetText()))
	} else

	// FLOAT
	if ctx.FLOAT_LIT() != nil {
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_FLOAT,
			bf.symbolTable.Add(
				ctx.FLOAT_LIT().GetSymbol().GetText()))
	} else

	// STRING
	if ctx.STRING_LIT() != nil {
		val := ctx.STRING_LIT().GetText()
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_STRING,
			bf.symbolTable.Add(val[1:len(val)-1]))
	} else

	// STRING INTERP
	if ctx.STRING_INTERP_LIT() != nil {
		var expr, val string
		var stream *antlr.InputStream

		val = ctx.STRING_INTERP_LIT().GetText()
		val = val[2 : len(val)-1]

		strBegin := 0
		exprBegin := strings.Index(val, meta.SYMBOL_LBRACE)
		exprEnd := -1
		exprNum := 0
		for exprBegin != -1 {

			exprEnd = strings.Index(val, meta.SYMBOL_RBRACE)
			if exprEnd == -1 {
				bf.err = fmt.Errorf("invalid string interpolation: %s", val)
				return
			}

			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_STRING,
				bf.symbolTable.Add(val[strBegin:exprBegin]))

			// START Parse expression
			expr = val[exprBegin+1 : exprEnd]
			stream = antlr.NewInputStream(expr)

			antlr.ParseTreeWalkerDefault.Walk(bf, NewpreludioParser(
				antlr.NewCommonTokenStream(NewpreludioLexer(stream), 0)).Expr())
			// END Parse expression

			bf.AppendInstruction(meta.OP_BINARY_ADD, 0, 0)

			val = val[exprEnd+1:]
			exprBegin = strings.Index(val, meta.SYMBOL_LBRACE)
			exprNum++
		}

		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_STRING,
			bf.symbolTable.Add(val))

		// add binary add instruction for each expression
		for i := 0; i < exprNum; i++ {
			bf.AppendInstruction(meta.OP_BINARY_ADD, 0, 0)
		}
	} else

	// STRING RAW
	if ctx.STRING_RAW_LIT() != nil {
		val := ctx.STRING_RAW_LIT().GetText()
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_STRING_RAW,
			bf.symbolTable.Add(val[2:len(val)-1]))
	} else

	// STRING PATH
	if ctx.STRING_PATH_LIT() != nil {
		val := ctx.STRING_PATH_LIT().GetText()
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_STRING_PATH,
			bf.symbolTable.Add(val[2:len(val)-1]))
	} else

	// REGEX
	if ctx.REGEX_LIT() != nil {
		val := ctx.REGEX_LIT().GetText()
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_REGEX,
			bf.symbolTable.Add(val[2:len(val)-1]))
	} else

	// DATE
	if ctx.DATE_LIT() != nil {
		val := ctx.DATE_LIT().GetText()
		bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DATE,
			bf.symbolTable.Add(val[2:len(val)-1]))
	} else

	// DURATION
	if ctx.DURATION_LIT() != nil {
		val := strings.Split(ctx.DURATION_LIT().GetText(), meta.SYMBOL_COLON)
		switch val[1] {
		case meta.SYMBOL_DURATION_MICROSECOND, meta.SYMBOL_DURATION_MICROSECOND_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_MICROSECOND,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_MILLISECOND, meta.SYMBOL_DURATION_MILLISECOND_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_MILLISECOND,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_SECOND, meta.SYMBOL_DURATION_SECOND_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_SECOND,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_MINUTE, meta.SYMBOL_DURATION_MINUTE_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_MINUTE,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_HOUR, meta.SYMBOL_DURATION_HOUR_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_HOUR,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_DAY, meta.SYMBOL_DURATION_DAY_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_DAY,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_WEEK, meta.SYMBOL_DURATION_WEEK_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_WEEK,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_MONTH, meta.SYMBOL_DURATION_MONTH_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_MONTH,
				bf.symbolTable.Add(val[0]))

		case meta.SYMBOL_DURATION_YEAR, meta.SYMBOL_DURATION_YEAR_SHORT:
			bf.AppendInstruction(meta.OP_PUSH_TERM, meta.TERM_DURATION_YEAR,
				bf.symbolTable.Add(val[0]))
		}
	}
}

// EnterList is called when production list is entered.
func (bf *ByteFeeder) EnterList(ctx *ListContext) {
	bf.AppendInstruction(meta.OP_START_LIST, 0, 0)
}

// ExitList is called when production list is exited.
func (bf *ByteFeeder) ExitList(ctx *ListContext) {
	// The number of elements is taken from the parse tree and carried in the
	// instruction itself. List elements are assign / multiAssign / exprCall
	// children of the list rule; unlike function-call parameters they do not
	// go through funcCallParam, so they emit no OP_END_CHUNCK of their own and
	// cannot be counted at run time. Reading the count here is also immune to
	// nesting: a function call inside a list emits OP_END_CHUNCK for each of
	// its own parameters, which must not be mistaken for elements of the
	// enclosing list.
	nElements := len(ctx.AllAssign()) + len(ctx.AllMultiAssign()) + len(ctx.AllExprCall())
	bf.AppendInstruction(meta.OP_END_LIST, 0, nElements)
}

// EnterNestedPipeline is called when production nestedPipeline is entered.
// func (bf *ByteFeeder) EnterNestedPipeline(ctx *NestedPipelineContext) {}

// ExitNestedPipeline is called when production nestedPipeline is exited.
// func (bf *ByteFeeder) ExitNestedPipeline(ctx *NestedPipelineContext) {}
