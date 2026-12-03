// Ports @eslint-community/eslint-utils 4.10.1 index.js: ReferenceTracker (READ, CALL,
// CONSTRUCT, ESM, isModifiedGlobal, isPassThrough, isHasSource, exceptDefault).

package eslintutils

import (
	"sort"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/scope"
)

// RefType is the kind of a tracked reference: ReferenceTracker.READ, CALL, CONSTRUCT or ESM.
type RefType int

const (
	READ RefType = iota + 1
	CALL
	CONSTRUCT
	ESM
)

// TraceMap is a trace map: what to report at this path (Read, Call, Construct: the info
// reported, nil when absent), whether it is an ES module (ESM, for iterateEsmReferences), and
// the property names below it. Order is the JavaScript object's insertion order of Props'
// names (the order references are reported in); when nil, the names are taken sorted.
type TraceMap struct {
	Read, Call, Construct any
	ESM                   bool
	Props                 map[string]*TraceMap
	Order                 []string
}

// get returns the info of a kind (nil when absent).
func (t *TraceMap) get(k RefType) any {
	switch k {
	case READ:
		return t.Read
	case CALL:
		return t.Call
	case CONSTRUCT:
		return t.Construct
	}
	return nil
}

// keys is Object.keys(traceMap): integer-like names ascending, then the others in Order.
func (t *TraceMap) keys() []string {
	o := jsval.NewObject()
	names := t.Order
	if names == nil {
		names = make([]string, 0, len(t.Props))
		for k := range t.Props {
			names = append(names, k)
		}
		sort.Strings(names)
	}
	for _, k := range names {
		if _, ok := t.Props[k]; ok {
			o.Set(k, true)
		}
	}
	return o.Keys()
}

func (t *TraceMap) has(key string) bool {
	_, ok := t.Props[key]
	return ok
}

// TrackedReference is one reference ReferenceTracker reports.
type TrackedReference struct {
	Node *ast.Node
	Path []string
	Type RefType
	Info any
}

// ReferenceTracker is the reference tracker.
type ReferenceTracker struct {
	variableStack     []*scope.Variable
	globalScope       *scope.Scope
	mode              string
	globalObjectNames []string
}

// ReferenceTrackerOptions are the tracker's options: Mode "strict" (default) or "legacy",
// GlobalObjectNames (default global, globalThis, self, window; nil for the default).
type ReferenceTrackerOptions struct {
	Mode              string
	GlobalObjectNames []string
}

// NewReferenceTracker is `new ReferenceTracker(globalScope, options)`.
func NewReferenceTracker(globalScope *scope.Scope, options ReferenceTrackerOptions) *ReferenceTracker {
	mode := options.Mode
	if mode == "" {
		mode = "strict"
	}
	names := options.GlobalObjectNames
	if names == nil {
		names = []string{"global", "globalThis", "self", "window"}
	}
	return &ReferenceTracker{globalScope: globalScope, mode: mode, globalObjectNames: append([]string(nil), names...)}
}

func isModifiedGlobal(variable *scope.Variable) bool {
	if variable == nil || len(variable.Defs) != 0 {
		return true
	}
	for _, r := range variable.References {
		if r.IsWrite() {
			return true
		}
	}
	return false
}

// isPassThrough checks if the value of a node is passed through to the parent syntax as-is.
func isPassThrough(node *ast.Node) bool {
	parent := node.Parent
	if parent == nil {
		return false
	}
	switch parent.Type {
	case "ConditionalExpression":
		return parent.Consequent == node || parent.Alternate == node
	case "LogicalExpression":
		return true
	case "SequenceExpression":
		return parent.Expressions[len(parent.Expressions)-1] == node
	case "ChainExpression":
		return true
	}
	return false
}

func isHasSource(node *ast.Node) bool {
	switch node.Type {
	case "ImportDeclaration", "ExportAllDeclaration", "ExportDefaultDeclaration", "ExportNamedDeclaration":
		return node.Source != nil
	}
	return false
}

type collector struct {
	out []TrackedReference
	err error
}

func (c *collector) yield(node *ast.Node, path []string, t RefType, info any) {
	c.out = append(c.out, TrackedReference{Node: node, Path: path, Type: t, Info: info})
}

func concatPath(path []string, key string) []string {
	return append(append(make([]string, 0, len(path)+1), path...), key)
}

// IterateGlobalReferences iterates the references of global variables.
func (rt *ReferenceTracker) IterateGlobalReferences(traceMap *TraceMap) []TrackedReference {
	c := &collector{}
	rt.iterateGlobalReferences(c, traceMap)
	return c.out
}

func (rt *ReferenceTracker) iterateGlobalReferences(c *collector, traceMap *TraceMap) {
	for _, key := range traceMap.keys() {
		nextTraceMap := traceMap.Props[key]
		path := []string{key}
		variable := rt.globalScope.Set[key]
		if isModifiedGlobal(variable) {
			continue
		}
		rt.iterateVariableReferences(c, variable, path, nextTraceMap, true)
	}
	for _, key := range rt.globalObjectNames {
		path := []string{}
		variable := rt.globalScope.Set[key]
		if isModifiedGlobal(variable) {
			continue
		}
		rt.iterateVariableReferences(c, variable, path, traceMap, false)
	}
}

// IterateCjsReferences iterates the references of CommonJS modules. The error is an
// *Unsupported when a require() argument's value cannot be reproduced.
func (rt *ReferenceTracker) IterateCjsReferences(traceMap *TraceMap) ([]TrackedReference, error) {
	c := &collector{}
	requireCall := &TraceMap{Props: map[string]*TraceMap{"require": {Call: true}}}
	for _, r := range rt.IterateGlobalReferences(requireCall) {
		node := r.Node
		var arg *ast.Node
		if len(node.Arguments) > 0 {
			arg = node.Arguments[0]
		}
		key, ok, err := GetStringIfConstant(arg, nil)
		if err != nil {
			return nil, err
		}
		if !ok || !traceMap.has(key) {
			continue
		}
		nextTraceMap := traceMap.Props[key]
		path := []string{key}
		if nextTraceMap.Read != nil {
			c.yield(node, path, READ, nextTraceMap.Read)
		}
		rt.iteratePropertyReferences(c, node, path, nextTraceMap)
	}
	return c.out, c.err
}

// IterateEsmReferences iterates the references of ES modules.
func (rt *ReferenceTracker) IterateEsmReferences(traceMap *TraceMap) ([]TrackedReference, error) {
	c := &collector{}
	programNode := rt.globalScope.Block
	for _, node := range programNode.BodyList {
		if !isHasSource(node) {
			continue
		}
		moduleID := node.Source.Str
		if !traceMap.has(moduleID) {
			continue
		}
		nextTraceMap := traceMap.Props[moduleID]
		path := []string{moduleID}
		if nextTraceMap.Read != nil {
			c.yield(node, path, READ, nextTraceMap.Read)
		}
		if node.Type == "ExportAllDeclaration" {
			for _, key := range nextTraceMap.keys() {
				exportTraceMap := nextTraceMap.Props[key]
				if exportTraceMap.Read != nil {
					c.yield(node, concatPath(path, key), READ, exportTraceMap.Read)
				}
			}
			continue
		}
		for _, specifier := range node.Specifiers {
			esm := nextTraceMap.ESM
			var tm *TraceMap
			switch {
			case esm:
				tm = nextTraceMap
			case rt.mode == "legacy":
				// {default: nextTraceMap, ...nextTraceMap}
				props := map[string]*TraceMap{"default": nextTraceMap}
				for k, v := range nextTraceMap.Props {
					props[k] = v
				}
				tm = &TraceMap{Read: nextTraceMap.Read, Call: nextTraceMap.Call, Construct: nextTraceMap.Construct, ESM: nextTraceMap.ESM, Props: props}
			default:
				tm = &TraceMap{Props: map[string]*TraceMap{"default": nextTraceMap}}
			}
			if esm {
				rt.iterateImportReferences(c, specifier, path, tm)
				continue
			}
			sub := &collector{}
			rt.iterateImportReferences(sub, specifier, path, tm)
			for _, report := range sub.out {
				var p []string
				for i, name := range report.Path {
					if !(i == 1 && name == "default") {
						p = append(p, name)
					}
				}
				report.Path = p
				if len(report.Path) >= 2 || report.Type != READ {
					c.out = append(c.out, report)
				}
			}
		}
	}
	return c.out, c.err
}

// IteratePropertyReferences iterates the property references for a given expression node.
// The error is an *Unsupported when a computed property name cannot be reproduced.
func (rt *ReferenceTracker) IteratePropertyReferences(node *ast.Node, traceMap *TraceMap) ([]TrackedReference, error) {
	c := &collector{}
	rt.iteratePropertyReferences(c, node, []string{}, traceMap)
	return c.out, c.err
}

func (rt *ReferenceTracker) iterateVariableReferences(c *collector, variable *scope.Variable, path []string, traceMap *TraceMap, shouldReport bool) {
	for _, v := range rt.variableStack {
		if v == variable {
			return
		}
	}
	rt.variableStack = append(rt.variableStack, variable)
	defer func() { rt.variableStack = rt.variableStack[:len(rt.variableStack)-1] }()
	for _, reference := range variable.References {
		if !reference.IsRead() {
			continue
		}
		node := reference.Identifier
		if shouldReport && traceMap.Read != nil {
			c.yield(node, path, READ, traceMap.Read)
		}
		rt.iteratePropertyReferences(c, node, path, traceMap)
	}
}

// propertyName is getPropertyName(node) for the tracker (no scope), recording a decline.
func (c *collector) propertyName(node *ast.Node) (string, bool) {
	name, ok, err := GetPropertyName(node, nil)
	if err != nil && c.err == nil {
		c.err = err
	}
	return name, ok && err == nil
}

func (rt *ReferenceTracker) iteratePropertyReferences(c *collector, rootNode *ast.Node, path []string, traceMap *TraceMap) {
	node := rootNode
	for isPassThrough(node) {
		node = node.Parent
	}
	parent := node.Parent
	if parent == nil {
		return
	}
	switch parent.Type {
	case "MemberExpression":
		if parent.Object == node {
			key, ok := c.propertyName(parent)
			if !ok || !traceMap.has(key) {
				return
			}
			path = concatPath(path, key)
			nextTraceMap := traceMap.Props[key]
			if nextTraceMap.Read != nil {
				c.yield(parent, path, READ, nextTraceMap.Read)
			}
			rt.iteratePropertyReferences(c, parent, path, nextTraceMap)
		}
	case "CallExpression":
		if parent.Callee == node && traceMap.Call != nil {
			c.yield(parent, path, CALL, traceMap.Call)
		}
	case "NewExpression":
		if parent.Callee == node && traceMap.Construct != nil {
			c.yield(parent, path, CONSTRUCT, traceMap.Construct)
		}
	case "AssignmentExpression":
		if parent.Right == node {
			rt.iterateLhsReferences(c, parent.Left, path, traceMap)
			rt.iteratePropertyReferences(c, parent, path, traceMap)
		}
	case "AssignmentPattern":
		if parent.Right == node {
			rt.iterateLhsReferences(c, parent.Left, path, traceMap)
		}
	case "VariableDeclarator":
		if parent.Init == node {
			rt.iterateLhsReferences(c, parent.ID, path, traceMap)
		}
	}
}

func (rt *ReferenceTracker) iterateLhsReferences(c *collector, patternNode *ast.Node, path []string, traceMap *TraceMap) {
	switch patternNode.Type {
	case "Identifier":
		if variable := FindVariable(rt.globalScope, patternNode); variable != nil {
			rt.iterateVariableReferences(c, variable, path, traceMap, false)
		}
	case "ObjectPattern":
		for _, property := range patternNode.Properties {
			key, ok := c.propertyName(property)
			if !ok || !traceMap.has(key) {
				continue
			}
			nextPath := concatPath(path, key)
			nextTraceMap := traceMap.Props[key]
			if nextTraceMap.Read != nil {
				c.yield(property, nextPath, READ, nextTraceMap.Read)
			}
			rt.iterateLhsReferences(c, property.Value, nextPath, nextTraceMap)
		}
	case "AssignmentPattern":
		rt.iterateLhsReferences(c, patternNode.Left, path, traceMap)
	}
}

func (rt *ReferenceTracker) iterateImportReferences(c *collector, specifierNode *ast.Node, path []string, traceMap *TraceMap) {
	switch specifierNode.Type {
	case "ImportSpecifier", "ImportDefaultSpecifier":
		key := "default"
		if specifierNode.Type == "ImportSpecifier" {
			key = moduleExportName(specifierNode.Imported)
		}
		if !traceMap.has(key) {
			return
		}
		path = concatPath(path, key)
		nextTraceMap := traceMap.Props[key]
		if nextTraceMap.Read != nil {
			c.yield(specifierNode, path, READ, nextTraceMap.Read)
		}
		if v := FindVariable(rt.globalScope, specifierNode.Local); v != nil {
			rt.iterateVariableReferences(c, v, path, nextTraceMap, false)
		}
	case "ImportNamespaceSpecifier":
		if v := FindVariable(rt.globalScope, specifierNode.Local); v != nil {
			rt.iterateVariableReferences(c, v, path, traceMap, false)
		}
	case "ExportSpecifier":
		key := moduleExportName(specifierNode.Local)
		if !traceMap.has(key) {
			return
		}
		path = concatPath(path, key)
		nextTraceMap := traceMap.Props[key]
		if nextTraceMap.Read != nil {
			c.yield(specifierNode, path, READ, nextTraceMap.Read)
		}
	}
}

// moduleExportName is an Identifier's name or a string Literal's value.
func moduleExportName(n *ast.Node) string {
	if n.Type == "Identifier" {
		return n.Name
	}
	return n.Str
}
