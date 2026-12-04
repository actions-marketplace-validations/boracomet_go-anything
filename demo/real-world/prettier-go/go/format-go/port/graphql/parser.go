// Port of graphql-js 17.1.0 src/language/parser.ts (parse with the options Prettier 3.10.1's
// src/language-graphql/parser-graphql.js passes: experimentalFragmentArguments) and of the
// node shapes and visitor keys of src/language/ast.ts (QueryDocumentKeys).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// graphql-js is MIT licensed, Copyright (c) GraphQL Contributors (LICENSE-graphql-js).
package graphql

// Node is a graphql-js AST node. One struct holds every kind; Kind says which fields are set.
type Node struct {
	Kind       string
	Start, End int // loc.start, loc.end

	// Value is Name/IntValue/FloatValue/EnumValue/StringValue's value, or the operation of an
	// OperationDefinition / OperationTypeDefinition.
	Value      string
	Bool       bool // BooleanValue.value
	Block      bool // StringValue.block
	Repeatable bool // DirectiveDefinition.repeatable

	Description, Name, Alias, Variable, Type, DefaultValue, SelectionSet, TypeCondition *Node
	ValueNode                                                                           *Node // Argument / ObjectField / FragmentArgument value

	Definitions, VariableDefinitions, Directives, Selections, Arguments, Values, Fields,
	Interfaces, Types, Locations, OperationTypes []*Node
}

// children are getChildren(node) with graphql-js's QueryDocumentKeys, in key order.
func (n *Node) children() []*Node {
	var out []*Node
	one := func(c *Node) {
		if c != nil {
			out = append(out, c)
		}
	}
	many := func(cs []*Node) { out = append(out, cs...) }
	switch n.Kind {
	case "Document":
		many(n.Definitions)
	case "OperationDefinition":
		one(n.Description)
		one(n.Name)
		many(n.VariableDefinitions)
		many(n.Directives)
		one(n.SelectionSet)
	case "VariableDefinition":
		one(n.Description)
		one(n.Variable)
		one(n.Type)
		one(n.DefaultValue)
		many(n.Directives)
	case "Variable", "NamedType":
		one(n.Name)
	case "SelectionSet":
		many(n.Selections)
	case "Field":
		one(n.Alias)
		one(n.Name)
		many(n.Arguments)
		many(n.Directives)
		one(n.SelectionSet)
	case "Argument", "FragmentArgument", "ObjectField":
		one(n.Name)
		one(n.ValueNode)
	case "FragmentSpread":
		one(n.Name)
		many(n.Arguments)
		many(n.Directives)
	case "InlineFragment":
		one(n.TypeCondition)
		many(n.Directives)
		one(n.SelectionSet)
	case "FragmentDefinition":
		one(n.Description)
		one(n.Name)
		many(n.VariableDefinitions)
		one(n.TypeCondition)
		many(n.Directives)
		one(n.SelectionSet)
	case "ListValue":
		many(n.Values)
	case "ObjectValue":
		many(n.Fields)
	case "Directive":
		one(n.Name)
		many(n.Arguments)
	case "ListType", "NonNullType", "OperationTypeDefinition":
		one(n.Type)
	case "SchemaDefinition":
		one(n.Description)
		many(n.Directives)
		many(n.OperationTypes)
	case "ScalarTypeDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Directives)
	case "ObjectTypeDefinition", "InterfaceTypeDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Interfaces)
		many(n.Directives)
		many(n.Fields)
	case "FieldDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Arguments)
		one(n.Type)
		many(n.Directives)
	case "InputValueDefinition":
		one(n.Description)
		one(n.Name)
		one(n.Type)
		one(n.DefaultValue)
		many(n.Directives)
	case "UnionTypeDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Directives)
		many(n.Types)
	case "EnumTypeDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Directives)
		many(n.Values)
	case "EnumValueDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Directives)
	case "InputObjectTypeDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Directives)
		many(n.Fields)
	case "DirectiveDefinition":
		one(n.Description)
		one(n.Name)
		many(n.Arguments)
		many(n.Directives)
		many(n.Locations)
	case "SchemaExtension":
		many(n.Directives)
		many(n.OperationTypes)
	case "DirectiveExtension", "ScalarTypeExtension":
		one(n.Name)
		many(n.Directives)
	case "ObjectTypeExtension", "InterfaceTypeExtension":
		one(n.Name)
		many(n.Interfaces)
		many(n.Directives)
		many(n.Fields)
	case "UnionTypeExtension":
		one(n.Name)
		many(n.Directives)
		many(n.Types)
	case "EnumTypeExtension":
		one(n.Name)
		many(n.Directives)
		many(n.Values)
	case "InputObjectTypeExtension":
		one(n.Name)
		many(n.Directives)
		many(n.Fields)
	}
	return out
}

// directiveLocations is graphql-js's DirectiveLocation enum (its keys).
var directiveLocations = map[string]bool{
	"QUERY": true, "MUTATION": true, "SUBSCRIPTION": true, "FIELD": true,
	"FRAGMENT_DEFINITION": true, "FRAGMENT_SPREAD": true, "INLINE_FRAGMENT": true,
	"VARIABLE_DEFINITION": true, "FRAGMENT_VARIABLE_DEFINITION": true, "SCHEMA": true,
	"SCALAR": true, "OBJECT": true, "FIELD_DEFINITION": true, "ARGUMENT_DEFINITION": true,
	"INTERFACE": true, "UNION": true, "ENUM": true, "ENUM_VALUE": true, "INPUT_OBJECT": true,
	"INPUT_FIELD_DEFINITION": true, "DIRECTIVE_DEFINITION": true,
}

type parser struct {
	lx  *lexer
	sof *token
}

// parse is graphql-js's parse(text, {experimentalFragmentArguments: true}); it returns the
// document and its comment tokens in order (Prettier's parseComments).
func parse(text string) (*Node, []*token, error) {
	p := &parser{lx: newLexer(text)}
	doc, err := p.parseDocument()
	if err != nil {
		return nil, nil, err
	}
	// Walk from SOF to EOF (ast.loc.startToken .. endToken).
	var comments []*token
	for t := p.sof; t != nil && t.kind != tokEOF; t = t.next {
		if t.kind == tokComment {
			comments = append(comments, t)
		}
	}
	return doc, comments, nil
}

func (p *parser) node(start *token, n *Node) *Node {
	n.Start = start.start
	n.End = p.lx.lastToken.end
	return n
}

func (p *parser) peek(k tokenKind) bool { return p.lx.token.kind == k }

func (p *parser) advanceLexer() error {
	_, err := p.lx.advance()
	return err
}

func (p *parser) expectToken(k tokenKind) (*token, error) {
	t := p.lx.token
	if t.kind == k {
		return t, p.advanceLexer()
	}
	return nil, p.lx.errorf(t.start, "Expected %s, found %s.", k, t.kind)
}

func (p *parser) expectOptionalToken(k tokenKind) (bool, error) {
	if p.lx.token.kind == k {
		return true, p.advanceLexer()
	}
	return false, nil
}

func (p *parser) expectKeyword(v string) error {
	t := p.lx.token
	if t.kind == tokName && t.value == v {
		return p.advanceLexer()
	}
	return p.lx.errorf(t.start, "Expected %q, found %s.", v, t.kind)
}

func (p *parser) expectOptionalKeyword(v string) (bool, error) {
	t := p.lx.token
	if t.kind == tokName && t.value == v {
		return true, p.advanceLexer()
	}
	return false, nil
}

func (p *parser) unexpected(t *token) error {
	if t == nil {
		t = p.lx.token
	}
	return p.lx.errorf(t.start, "Unexpected %s.", t.kind)
}

// any_ is graphql-js's any: open, zero or more items, close.
func (p *parser) any_(open tokenKind, fn func() (*Node, error), close tokenKind) ([]*Node, error) {
	if _, err := p.expectToken(open); err != nil {
		return nil, err
	}
	nodes := []*Node{}
	for {
		ok, err := p.expectOptionalToken(close)
		if err != nil {
			return nil, err
		}
		if ok {
			return nodes, nil
		}
		n, err := fn()
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
}

func (p *parser) manyItems(fn func() (*Node, error), close tokenKind) ([]*Node, error) {
	var nodes []*Node
	for {
		n, err := fn()
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
		ok, err := p.expectOptionalToken(close)
		if err != nil {
			return nil, err
		}
		if ok {
			return nodes, nil
		}
	}
}

func (p *parser) optionalMany(open tokenKind, fn func() (*Node, error), close tokenKind) ([]*Node, error) {
	ok, err := p.expectOptionalToken(open)
	if err != nil || !ok {
		return nil, err
	}
	return p.manyItems(fn, close)
}

func (p *parser) many(open tokenKind, fn func() (*Node, error), close tokenKind) ([]*Node, error) {
	if _, err := p.expectToken(open); err != nil {
		return nil, err
	}
	return p.manyItems(fn, close)
}

func (p *parser) delimitedMany(delim tokenKind, fn func() (*Node, error)) ([]*Node, error) {
	if _, err := p.expectOptionalToken(delim); err != nil {
		return nil, err
	}
	var nodes []*Node
	for {
		n, err := fn()
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
		ok, err := p.expectOptionalToken(delim)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nodes, nil
		}
	}
}

func (p *parser) parseName() (*Node, error) {
	t, err := p.expectToken(tokName)
	if err != nil {
		return nil, err
	}
	return p.node(t, &Node{Kind: "Name", Value: t.value}), nil
}

func (p *parser) parseDocument() (*Node, error) {
	start := p.lx.token
	p.sof = start
	defs, err := p.many(tokSOF, p.parseDefinition, tokEOF)
	if err != nil {
		return nil, err
	}
	return p.node(start, &Node{Kind: "Document", Definitions: defs}), nil
}

func (p *parser) peekDescription() bool { return p.peek(tokString) || p.peek(tokBlockString) }

func (p *parser) parseDefinition() (*Node, error) {
	if p.peek(tokBraceL) {
		return p.parseOperationDefinition()
	}
	hasDescription := p.peekDescription()
	keyword := p.lx.token
	if hasDescription {
		var err error
		if keyword, err = p.lx.lookahead(); err != nil {
			return nil, err
		}
	}
	if hasDescription && keyword.kind == tokBraceL {
		return nil, p.lx.errorf(p.lx.token.start, "Unexpected description, descriptions are not supported on shorthand queries.")
	}
	if keyword.kind == tokName {
		switch keyword.value {
		case "schema":
			return p.parseSchemaDefinition()
		case "scalar":
			return p.parseScalarTypeDefinition()
		case "type":
			return p.parseObjectTypeDefinition("ObjectTypeDefinition", "type")
		case "interface":
			return p.parseObjectTypeDefinition("InterfaceTypeDefinition", "interface")
		case "union":
			return p.parseUnionTypeDefinition()
		case "enum":
			return p.parseEnumTypeDefinition()
		case "input":
			return p.parseInputObjectTypeDefinition()
		case "directive":
			return p.parseDirectiveDefinition()
		case "query", "mutation", "subscription":
			return p.parseOperationDefinition()
		case "fragment":
			return p.parseFragmentDefinition()
		}
		if hasDescription {
			return nil, p.lx.errorf(p.lx.token.start, "Unexpected description, only GraphQL definitions support descriptions.")
		}
		if keyword.value == "extend" {
			return p.parseTypeSystemExtension()
		}
	}
	return nil, p.unexpected(keyword)
}

func (p *parser) parseDescription() (*Node, error) {
	if p.peekDescription() {
		return p.parseStringLiteral()
	}
	return nil, nil
}

func (p *parser) parseOperationDefinition() (*Node, error) {
	start := p.lx.token
	if p.peek(tokBraceL) {
		ss, err := p.parseSelectionSet()
		if err != nil {
			return nil, err
		}
		return p.node(start, &Node{Kind: "OperationDefinition", Value: "query", SelectionSet: ss}), nil
	}
	n := &Node{Kind: "OperationDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if n.Value, err = p.parseOperationType(); err != nil {
		return nil, err
	}
	if p.peek(tokName) {
		if n.Name, err = p.parseName(); err != nil {
			return nil, err
		}
	}
	if n.VariableDefinitions, err = p.parseVariableDefinitions(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(false); err != nil {
		return nil, err
	}
	if n.SelectionSet, err = p.parseSelectionSet(); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseOperationType() (string, error) {
	t, err := p.expectToken(tokName)
	if err != nil {
		return "", err
	}
	switch t.value {
	case "query", "mutation", "subscription":
		return t.value, nil
	}
	return "", p.unexpected(t)
}

func (p *parser) parseVariableDefinitions() ([]*Node, error) {
	return p.optionalMany(tokParenL, p.parseVariableDefinition, tokParenR)
}

func (p *parser) parseVariableDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "VariableDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if n.Variable, err = p.parseVariable(); err != nil {
		return nil, err
	}
	if _, err = p.expectToken(tokColon); err != nil {
		return nil, err
	}
	if n.Type, err = p.parseTypeReference(); err != nil {
		return nil, err
	}
	ok, err := p.expectOptionalToken(tokEquals)
	if err != nil {
		return nil, err
	}
	if ok {
		if n.DefaultValue, err = p.parseValueLiteral(true); err != nil {
			return nil, err
		}
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseVariable() (*Node, error) {
	start := p.lx.token
	if _, err := p.expectToken(tokDollar); err != nil {
		return nil, err
	}
	name, err := p.parseName()
	if err != nil {
		return nil, err
	}
	return p.node(start, &Node{Kind: "Variable", Name: name}), nil
}

func (p *parser) parseSelectionSet() (*Node, error) {
	start := p.lx.token
	sels, err := p.any_(tokBraceL, p.parseSelection, tokBraceR)
	if err != nil {
		return nil, err
	}
	return p.node(start, &Node{Kind: "SelectionSet", Selections: sels}), nil
}

func (p *parser) parseSelection() (*Node, error) {
	if p.peek(tokSpread) {
		return p.parseFragment()
	}
	return p.parseField()
}

func (p *parser) parseField() (*Node, error) {
	start := p.lx.token
	nameOrAlias, err := p.parseName()
	if err != nil {
		return nil, err
	}
	n := &Node{Kind: "Field"}
	ok, err := p.expectOptionalToken(tokColon)
	if err != nil {
		return nil, err
	}
	if ok {
		n.Alias = nameOrAlias
		if n.Name, err = p.parseName(); err != nil {
			return nil, err
		}
	} else {
		n.Name = nameOrAlias
	}
	if n.Arguments, err = p.parseArguments(false); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(false); err != nil {
		return nil, err
	}
	if p.peek(tokBraceL) {
		if n.SelectionSet, err = p.parseSelectionSet(); err != nil {
			return nil, err
		}
	}
	return p.node(start, n), nil
}

func (p *parser) parseArguments(isConst bool) ([]*Node, error) {
	return p.optionalMany(tokParenL, func() (*Node, error) { return p.parseArgument("Argument", isConst) }, tokParenR)
}

func (p *parser) parseArgument(kind string, isConst bool) (*Node, error) {
	start := p.lx.token
	name, err := p.parseName()
	if err != nil {
		return nil, err
	}
	if _, err := p.expectToken(tokColon); err != nil {
		return nil, err
	}
	v, err := p.parseValueLiteral(isConst)
	if err != nil {
		return nil, err
	}
	return p.node(start, &Node{Kind: kind, Name: name, ValueNode: v}), nil
}

func (p *parser) parseFragment() (*Node, error) {
	start := p.lx.token
	if _, err := p.expectToken(tokSpread); err != nil {
		return nil, err
	}
	hasTypeCondition, err := p.expectOptionalKeyword("on")
	if err != nil {
		return nil, err
	}
	if !hasTypeCondition && p.peek(tokName) {
		n := &Node{Kind: "FragmentSpread"}
		if n.Name, err = p.parseFragmentName(); err != nil {
			return nil, err
		}
		if p.peek(tokParenL) {
			n.Arguments, err = p.optionalMany(tokParenL, func() (*Node, error) { return p.parseArgument("FragmentArgument", false) }, tokParenR)
			if err != nil {
				return nil, err
			}
		}
		if n.Directives, err = p.parseDirectives(false); err != nil {
			return nil, err
		}
		return p.node(start, n), nil
	}
	n := &Node{Kind: "InlineFragment"}
	if hasTypeCondition {
		if n.TypeCondition, err = p.parseNamedType(); err != nil {
			return nil, err
		}
	}
	if n.Directives, err = p.parseDirectives(false); err != nil {
		return nil, err
	}
	if n.SelectionSet, err = p.parseSelectionSet(); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseFragmentDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "FragmentDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("fragment"); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseFragmentName(); err != nil {
		return nil, err
	}
	if n.VariableDefinitions, err = p.parseVariableDefinitions(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("on"); err != nil {
		return nil, err
	}
	if n.TypeCondition, err = p.parseNamedType(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(false); err != nil {
		return nil, err
	}
	if n.SelectionSet, err = p.parseSelectionSet(); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseFragmentName() (*Node, error) {
	if p.lx.token.hasValue && p.lx.token.value == "on" {
		return nil, p.unexpected(nil)
	}
	return p.parseName()
}

func (p *parser) parseValueLiteral(isConst bool) (*Node, error) {
	t := p.lx.token
	switch t.kind {
	case tokBracketL:
		item := func() (*Node, error) { return p.parseValueLiteral(isConst) }
		vals, err := p.any_(tokBracketL, item, tokBracketR)
		if err != nil {
			return nil, err
		}
		return p.node(t, &Node{Kind: "ListValue", Values: vals}), nil
	case tokBraceL:
		item := func() (*Node, error) { return p.parseArgument("ObjectField", isConst) }
		fields, err := p.any_(tokBraceL, item, tokBraceR)
		if err != nil {
			return nil, err
		}
		return p.node(t, &Node{Kind: "ObjectValue", Fields: fields}), nil
	case tokInt, tokFloat:
		if err := p.advanceLexer(); err != nil {
			return nil, err
		}
		kind := "IntValue"
		if t.kind == tokFloat {
			kind = "FloatValue"
		}
		return p.node(t, &Node{Kind: kind, Value: t.value}), nil
	case tokString, tokBlockString:
		return p.parseStringLiteral()
	case tokName:
		if err := p.advanceLexer(); err != nil {
			return nil, err
		}
		switch t.value {
		case "true":
			return p.node(t, &Node{Kind: "BooleanValue", Bool: true}), nil
		case "false":
			return p.node(t, &Node{Kind: "BooleanValue"}), nil
		case "null":
			return p.node(t, &Node{Kind: "NullValue"}), nil
		}
		return p.node(t, &Node{Kind: "EnumValue", Value: t.value}), nil
	case tokDollar:
		if isConst {
			return nil, p.lx.errorf(t.start, "Unexpected variable in constant value.")
		}
		return p.parseVariable()
	}
	return nil, p.unexpected(nil)
}

func (p *parser) parseStringLiteral() (*Node, error) {
	t := p.lx.token
	if err := p.advanceLexer(); err != nil {
		return nil, err
	}
	return p.node(t, &Node{Kind: "StringValue", Value: t.value, Block: t.kind == tokBlockString}), nil
}

func (p *parser) parseDirectives(isConst bool) ([]*Node, error) {
	var ds []*Node
	for p.peek(tokAt) {
		start := p.lx.token
		if _, err := p.expectToken(tokAt); err != nil {
			return nil, err
		}
		name, err := p.parseName()
		if err != nil {
			return nil, err
		}
		args, err := p.parseArguments(isConst)
		if err != nil {
			return nil, err
		}
		ds = append(ds, p.node(start, &Node{Kind: "Directive", Name: name, Arguments: args}))
	}
	return ds, nil
}

func (p *parser) parseTypeReference() (*Node, error) {
	start := p.lx.token
	var typ *Node
	ok, err := p.expectOptionalToken(tokBracketL)
	if err != nil {
		return nil, err
	}
	if ok {
		inner, err := p.parseTypeReference()
		if err != nil {
			return nil, err
		}
		if _, err := p.expectToken(tokBracketR); err != nil {
			return nil, err
		}
		typ = p.node(start, &Node{Kind: "ListType", Type: inner})
	} else if typ, err = p.parseNamedType(); err != nil {
		return nil, err
	}
	ok, err = p.expectOptionalToken(tokBang)
	if err != nil {
		return nil, err
	}
	if ok {
		return p.node(start, &Node{Kind: "NonNullType", Type: typ}), nil
	}
	return typ, nil
}

func (p *parser) parseNamedType() (*Node, error) {
	start := p.lx.token
	name, err := p.parseName()
	if err != nil {
		return nil, err
	}
	return p.node(start, &Node{Kind: "NamedType", Name: name}), nil
}

func (p *parser) parseSchemaDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "SchemaDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("schema"); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	if n.OperationTypes, err = p.many(tokBraceL, p.parseOperationTypeDefinition, tokBraceR); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseOperationTypeDefinition() (*Node, error) {
	start := p.lx.token
	op, err := p.parseOperationType()
	if err != nil {
		return nil, err
	}
	if _, err := p.expectToken(tokColon); err != nil {
		return nil, err
	}
	typ, err := p.parseNamedType()
	if err != nil {
		return nil, err
	}
	return p.node(start, &Node{Kind: "OperationTypeDefinition", Value: op, Type: typ}), nil
}

func (p *parser) parseScalarTypeDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "ScalarTypeDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("scalar"); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

// parseObjectTypeDefinition parses an object type or an interface (same shape).
func (p *parser) parseObjectTypeDefinition(kind, keyword string) (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: kind}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword(keyword); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Interfaces, err = p.parseImplementsInterfaces(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	if n.Fields, err = p.optionalMany(tokBraceL, p.parseFieldDefinition, tokBraceR); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseImplementsInterfaces() ([]*Node, error) {
	ok, err := p.expectOptionalKeyword("implements")
	if err != nil || !ok {
		return nil, err
	}
	return p.delimitedMany(tokAmp, p.parseNamedType)
}

func (p *parser) parseFieldDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "FieldDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Arguments, err = p.optionalMany(tokParenL, p.parseInputValueDef, tokParenR); err != nil {
		return nil, err
	}
	if _, err = p.expectToken(tokColon); err != nil {
		return nil, err
	}
	if n.Type, err = p.parseTypeReference(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseInputValueDef() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "InputValueDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if _, err = p.expectToken(tokColon); err != nil {
		return nil, err
	}
	if n.Type, err = p.parseTypeReference(); err != nil {
		return nil, err
	}
	ok, err := p.expectOptionalToken(tokEquals)
	if err != nil {
		return nil, err
	}
	if ok {
		if n.DefaultValue, err = p.parseValueLiteral(true); err != nil {
			return nil, err
		}
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseUnionTypeDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "UnionTypeDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("union"); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	if n.Types, err = p.parseUnionMemberTypes(); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseUnionMemberTypes() ([]*Node, error) {
	ok, err := p.expectOptionalToken(tokEquals)
	if err != nil || !ok {
		return nil, err
	}
	return p.delimitedMany(tokPipe, p.parseNamedType)
}

func (p *parser) parseEnumTypeDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "EnumTypeDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("enum"); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	if n.Values, err = p.optionalMany(tokBraceL, p.parseEnumValueDefinition, tokBraceR); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseEnumValueDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "EnumValueDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if v := p.lx.token; v.hasValue && (v.value == "true" || v.value == "false" || v.value == "null") {
		return nil, p.lx.errorf(v.start, "%s is reserved and cannot be used for an enum value.", v.value)
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseInputObjectTypeDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "InputObjectTypeDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("input"); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	if n.Fields, err = p.optionalMany(tokBraceL, p.parseInputValueDef, tokBraceR); err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}

func (p *parser) parseTypeSystemExtension() (*Node, error) {
	keyword, err := p.lx.lookahead()
	if err != nil {
		return nil, err
	}
	if keyword.kind == tokName {
		switch keyword.value {
		case "schema", "scalar", "type", "interface", "union", "enum", "input", "directive":
			return p.parseExtension(keyword.value)
		}
	}
	return nil, p.unexpected(keyword)
}

// parseExtension is parseSchemaExtension, parseScalarTypeExtension, ... parseDirectiveExtension.
func (p *parser) parseExtension(keyword string) (*Node, error) {
	start := p.lx.token
	if err := p.expectKeyword("extend"); err != nil {
		return nil, err
	}
	if err := p.expectKeyword(keyword); err != nil {
		return nil, err
	}
	n := &Node{}
	var err error
	if keyword == "directive" {
		if _, err = p.expectToken(tokAt); err != nil {
			return nil, err
		}
	}
	if keyword != "schema" {
		if n.Name, err = p.parseName(); err != nil {
			return nil, err
		}
	}
	if keyword == "type" || keyword == "interface" {
		if n.Interfaces, err = p.parseImplementsInterfaces(); err != nil {
			return nil, err
		}
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	var empty bool
	switch keyword {
	case "schema":
		n.Kind = "SchemaExtension"
		n.OperationTypes, err = p.optionalMany(tokBraceL, p.parseOperationTypeDefinition, tokBraceR)
		empty = n.Directives == nil && n.OperationTypes == nil
	case "scalar":
		n.Kind = "ScalarTypeExtension"
		empty = n.Directives == nil
	case "type", "interface":
		n.Kind = "ObjectTypeExtension"
		if keyword == "interface" {
			n.Kind = "InterfaceTypeExtension"
		}
		n.Fields, err = p.optionalMany(tokBraceL, p.parseFieldDefinition, tokBraceR)
		empty = n.Interfaces == nil && n.Directives == nil && n.Fields == nil
	case "union":
		n.Kind = "UnionTypeExtension"
		n.Types, err = p.parseUnionMemberTypes()
		empty = n.Directives == nil && n.Types == nil
	case "enum":
		n.Kind = "EnumTypeExtension"
		n.Values, err = p.optionalMany(tokBraceL, p.parseEnumValueDefinition, tokBraceR)
		empty = n.Directives == nil && n.Values == nil
	case "input":
		n.Kind = "InputObjectTypeExtension"
		n.Fields, err = p.optionalMany(tokBraceL, p.parseInputValueDef, tokBraceR)
		empty = n.Directives == nil && n.Fields == nil
	case "directive":
		n.Kind = "DirectiveExtension"
		empty = n.Directives == nil
	}
	if err != nil {
		return nil, err
	}
	if empty {
		return nil, p.unexpected(nil)
	}
	return p.node(start, n), nil
}

func (p *parser) parseDirectiveDefinition() (*Node, error) {
	start := p.lx.token
	n := &Node{Kind: "DirectiveDefinition"}
	var err error
	if n.Description, err = p.parseDescription(); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("directive"); err != nil {
		return nil, err
	}
	if _, err = p.expectToken(tokAt); err != nil {
		return nil, err
	}
	if n.Name, err = p.parseName(); err != nil {
		return nil, err
	}
	if n.Arguments, err = p.optionalMany(tokParenL, p.parseInputValueDef, tokParenR); err != nil {
		return nil, err
	}
	if n.Directives, err = p.parseDirectives(true); err != nil {
		return nil, err
	}
	if n.Repeatable, err = p.expectOptionalKeyword("repeatable"); err != nil {
		return nil, err
	}
	if err = p.expectKeyword("on"); err != nil {
		return nil, err
	}
	n.Locations, err = p.delimitedMany(tokPipe, func() (*Node, error) {
		start := p.lx.token
		name, err := p.parseName()
		if err != nil {
			return nil, err
		}
		if directiveLocations[name.Value] {
			return name, nil
		}
		return nil, p.unexpected(start)
	})
	if err != nil {
		return nil, err
	}
	return p.node(start, n), nil
}
