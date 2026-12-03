package port

import (
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf16"

	"report_go/goany"
)

func typeError(msg string) error { return errors.New("TypeError: " + msg) }

func cannotRead(of *jv, key string) error {
	return typeError("Cannot read properties of " + of.toJSString() + " (reading '" + key + "')")
}

// readProp is `v.key`: a TypeError on null and undefined.
func readProp(v *jv, key string) (*jv, error) {
	if v.kind == kUndefined || v.kind == kNull {
		return nil, cannotRead(v, key)
	}
	return v.get(key), nil
}

func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

// jsString is String(v) as code units.
func jsString(v *jv) []uint16 {
	if v.kind == kString {
		return v.str
	}
	return units(v.toJSString())
}

// isJSSpace is JavaScript's white space and line terminators (trim, \s).
func isJSSpace(u uint16) bool {
	switch {
	case u >= 0x9 && u <= 0xD, u == ' ', u == 0xA0, u == 0x1680, u >= 0x2000 && u <= 0x200A,
		u == 0x2028, u == 0x2029, u == 0x202F, u == 0x205F, u == 0x3000, u == 0xFEFF:
		return true
	}
	return false
}

func trimUnits(s []uint16) []uint16 {
	start, end := 0, len(s)
	for start < end && isJSSpace(s[start]) {
		start++
	}
	for end > start && isJSSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func indexUnits(s, sub []uint16, from int) int {
	for i := max(from, 0); i+len(sub) <= len(s); i++ {
		if slices.Equal(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// ---- interpolate (lib/linter/interpolate.js) ----

// objectProto is what every object inherits from Object.prototype: String() of each.
var objectProto = map[string]string{
	"constructor":          "function Object() { [native code] }",
	"__defineGetter__":     "function __defineGetter__() { [native code] }",
	"__defineSetter__":     "function __defineSetter__() { [native code] }",
	"hasOwnProperty":       "function hasOwnProperty() { [native code] }",
	"__lookupGetter__":     "function __lookupGetter__() { [native code] }",
	"__lookupSetter__":     "function __lookupSetter__() { [native code] }",
	"isPrototypeOf":        "function isPrototypeOf() { [native code] }",
	"propertyIsEnumerable": "function propertyIsEnumerable() { [native code] }",
	"toString":             "function toString() { [native code] }",
	"valueOf":              "function valueOf() { [native code] }",
	"toLocaleString":       "function toLocaleString() { [native code] }",
	"__proto__":            "[object Object]",
}

// arrayProto is what an array adds to Object.prototype's names.
var arrayProto = []string{
	"at", "concat", "copyWithin", "entries", "every", "fill", "filter", "find", "findIndex",
	"findLast", "findLastIndex", "flat", "flatMap", "forEach", "includes", "indexOf", "join",
	"keys", "lastIndexOf", "map", "pop", "push", "reduce", "reduceRight", "reverse", "shift",
	"slice", "some", "sort", "splice", "toLocaleString", "toReversed", "toSorted", "toSpliced",
	"toString", "unshift", "values", "with",
}

// lookup is `key in data ? data[key] : none`, as text: own properties first, then the
// prototypes'.
func lookup(data *jv, key string) ([]uint16, bool) {
	switch data.kind {
	case kObject:
		for _, m := range data.obj {
			if m.key == key {
				return jsString(m.val), true
			}
		}
	case kArray:
		if key == "length" {
			return units(strconv.Itoa(len(data.arr))), true
		}
		if i, ok := arrayIndex(key); ok && i < len(data.arr) {
			return jsString(data.arr[i]), true
		}
		switch {
		case key == "constructor":
			return units("function Array() { [native code] }"), true
		case key == "__proto__":
			return []uint16{}, true // Array.prototype, an empty array
		case slices.Contains(arrayProto, key):
			return units("function " + key + "() { [native code] }"), true
		}
	}
	if text, ok := objectProto[key]; ok {
		return units(text), true
	}
	return nil, false
}

// Interpolate is the port of `interpolate` (lib/go/report.ts:17).
func Interpolate(text string, data goany.Value) (string, error) {
	out, err := interpolate(units(text), decode(data))
	if err != nil {
		return "", err
	}
	return string(utf16.Decode(out)), nil
}

func interpolate(text []uint16, data *jv) ([]uint16, error) {
	if !data.truthy() {
		return text, nil
	}
	open := []uint16{'{', '{'}
	if indexUnits(text, open, 0) < 0 {
		return text, nil
	}
	var out []uint16
	last := 0
	// /\{\{([^{}]+)\}\}/gu
	for i := 0; i+1 < len(text); {
		if text[i] != '{' || text[i+1] != '{' {
			i++
			continue
		}
		j := i + 2
		for j < len(text) && text[j] != '{' && text[j] != '}' {
			j++
		}
		if j == i+2 || j+1 >= len(text) || text[j] != '}' || text[j+1] != '}' {
			i++
			continue
		}
		term := string(utf16.Decode(trimUnits(text[i+2 : j])))
		switch data.kind {
		case kObject, kArray, kSpecial:
		default:
			return nil, typeError("Cannot use 'in' operator to search for '" + term + "' in " + data.toJSString())
		}
		out = append(out, text[last:i]...)
		if value, ok := lookup(data, term); ok {
			out = append(out, value...)
		} else {
			out = append(out, text[i:j+2]...)
		}
		i = j + 2
		last = i
	}
	return append(out, text[last:]...), nil
}

// ---- applyFixes (lib/linter/source-code-fixer.js) ----

const bom = 0xFEFF

// lessThan is the abstract relational comparison a < b.
func lessThan(a, b *jv) bool {
	if a.kind == kString && b.kind == kString {
		return slices.Compare(a.str, b.str) < 0
	}
	return a.toNumber() < b.toNumber()
}

// greaterEq is a >= b: false when either side is NaN.
func greaterEq(a, b *jv) bool {
	if a.kind == kString && b.kind == kString {
		return slices.Compare(a.str, b.str) >= 0
	}
	return a.toNumber() >= b.toNumber()
}

func num(f float64) *jv { return &jv{kind: kNumber, num: f} }

// sliceUnits is String.prototype.slice for non-negative bounds.
func sliceUnits(s []uint16, start, end float64) []uint16 {
	clamp := func(f float64) int {
		switch {
		case math.IsNaN(f):
			return 0
		case f > float64(len(s)):
			return len(s)
		}
		return int(f)
	}
	from, to := clamp(start), clamp(end)
	if from >= to {
		return nil
	}
	return s[from:to]
}

// jsMax is Math.max(0, x).
func jsMax0(x *jv) float64 {
	n := x.toNumber()
	if math.IsNaN(n) {
		return n
	}
	return math.Max(0, n)
}

// v8Sort is Array.prototype.sort with a comparator as V8 runs it: undefined elements last, and
// for fewer than 64 elements one run found by CountAndMakeRun and extended by binary
// insertion, which is what TimSort does at that size (and decides the order a comparator that
// answers NaN gives). Longer arrays are sorted stably, which TimSort also is.
func v8Sort(items []*jv, cmp func(a, b *jv) (float64, error)) ([]*jv, error) {
	var list, undef []*jv
	for _, it := range items {
		if it.kind == kUndefined {
			undef = append(undef, it)
		} else {
			list = append(list, it)
		}
	}
	n := len(list)
	if n >= 64 {
		var err error
		slices.SortStableFunc(list, func(a, b *jv) int {
			o, e := cmp(a, b)
			if e != nil && err == nil {
				err = e
			}
			if o < 0 {
				return -1
			}
			if o > 0 {
				return 1
			}
			return 0
		})
		return append(list, undef...), err
	}
	if n >= 2 {
		// CountAndMakeRun(0, n)
		run := 2
		order, err := cmp(list[1], list[0])
		if err != nil {
			return nil, err
		}
		descending := order < 0
		prev := list[1]
		for i := 2; i < n; i++ {
			order, err := cmp(list[i], prev)
			if err != nil {
				return nil, err
			}
			if descending {
				if order >= 0 {
					break
				}
			} else if order < 0 {
				break
			}
			prev = list[i]
			run++
		}
		if descending {
			slices.Reverse(list[:run])
		}
		// BinaryInsertionSort(0, run, n)
		for start := run; start < n; start++ {
			pivot := list[start]
			left, right := 0, start
			for left < right {
				mid := left + (right-left)>>1
				order, err := cmp(pivot, list[mid])
				if err != nil {
					return nil, err
				}
				if order < 0 {
					right = mid
				} else {
					left = mid + 1
				}
			}
			copy(list[left+1:start+1], list[left:start])
			list[left] = pivot
		}
	}
	return append(list, undef...), nil
}

// fixRange is problem.fix.range[i].
func fixRange(problem *jv, i int) (*jv, error) {
	fix := problem.get("fix")
	r, err := readProp(fix, "range")
	if err != nil {
		return nil, err
	}
	return readProp(r, strconv.Itoa(i))
}

// minus is `a - b`.
func minus(a, b *jv) float64 { return a.toNumber() - b.toNumber() }

func compareByFixRange(a, b *jv) (float64, error) {
	a0, err := fixRange(a, 0)
	if err != nil {
		return 0, err
	}
	b0, err := fixRange(b, 0)
	if err != nil {
		return 0, err
	}
	if d := minus(a0, b0); d != 0 && !math.IsNaN(d) {
		return d, nil
	}
	a1, err := fixRange(a, 1)
	if err != nil {
		return 0, err
	}
	b1, err := fixRange(b, 1)
	if err != nil {
		return 0, err
	}
	return minus(a1, b1), nil
}

func compareByLocation(a, b *jv) (float64, error) {
	al, err := readProp(a, "line")
	if err != nil {
		return 0, err
	}
	bl, err := readProp(b, "line")
	if err != nil {
		return 0, err
	}
	if d := minus(al, bl); d != 0 && !math.IsNaN(d) {
		return d, nil
	}
	ac, err := readProp(a, "column")
	if err != nil {
		return 0, err
	}
	bc, err := readProp(b, "column")
	if err != nil {
		return 0, err
	}
	return minus(ac, bc), nil
}

// forEachTarget checks what `x.forEach(...)` needs: an array.
func forEachTarget(x *jv, name string) ([]*jv, error) {
	switch x.kind {
	case kUndefined, kNull:
		return nil, cannotRead(x, "forEach")
	case kArray:
		return x.arr, nil
	}
	return nil, typeError(name + ".forEach is not a function")
}

// ApplyFixes is the port of `applyFixes` (lib/go/report.ts:22).
func ApplyFixes(sourceText string, messages goany.Value, shouldFix bool) (goany.Value, error) {
	out, err := applyFixes(units(sourceText), decode(messages), shouldFix)
	if err != nil {
		return goany.Value{}, err
	}
	return out.encode(), nil
}

func result(fixed bool, messages *jv, output []uint16) *jv {
	return newObject(member{"fixed", &jv{kind: kBool, b: fixed}}, member{"messages", messages}, member{"output", newString(output)})
}

func applyFixes(source []uint16, messages *jv, shouldFix bool) (*jv, error) {
	if !shouldFix {
		return result(false, messages, source), nil
	}
	var remaining, fixes []*jv
	text := source
	var output []uint16
	if len(source) > 0 && source[0] == bom {
		text = source[1:]
		output = []uint16{bom}
	}
	lastPos := num(math.Inf(-1))

	list, err := forEachTarget(messages, "messages")
	if err != nil {
		return nil, err
	}
	for _, problem := range list {
		if problem.kind == kUndefined || problem.kind == kNull {
			return nil, typeError("Cannot convert undefined or null to object")
		}
		if problem.kind == kObject && problem.get("fix").truthy() {
			fixes = append(fixes, problem)
		} else {
			remaining = append(remaining, problem)
		}
	}
	if len(fixes) == 0 {
		return result(false, messages, source), nil
	}
	sorted, err := v8Sort(fixes, compareByFixRange)
	if err != nil {
		return nil, err
	}
	for _, problem := range sorted {
		// attemptFix
		fix := problem.get("fix")
		r, err := readProp(fix, "range")
		if err != nil {
			return nil, err
		}
		start, err := readProp(r, "0")
		if err != nil {
			return nil, err
		}
		end := r.get("1")
		if greaterEq(lastPos, start) || lessThan(end, start) {
			remaining = append(remaining, problem)
			continue
		}
		startsAtZero := start.kind == kNumber && start.num == 0
		if lessThan(start, num(0)) && greaterEq(end, num(0)) {
			output = nil
		} else if startsAtZero {
			t, err := readProp(fix, "text")
			if err != nil {
				return nil, err
			}
			if t.kind != kString {
				return nil, typeError("fix.text.startsWith is not a function")
			}
			if len(t.str) > 0 && t.str[0] == bom {
				output = nil
			}
		}
		output = append(output, sliceUnits(text, jsMax0(lastPos), jsMax0(start))...)
		output = append(output, jsString(fix.get("text"))...)
		lastPos = end
	}
	output = append(output, sliceUnits(text, jsMax0(lastPos), float64(len(text)))...)
	sortedRemaining, err := v8Sort(remaining, compareByLocation)
	if err != nil {
		return nil, err
	}
	return result(true, &jv{kind: kArray, arr: sortedRemaining}, output), nil
}

// ---- formatStylish (lib/cli-engine/formatters/stylish.js, lib/shared/text-table.js) ----

// style is one of util.inspect.colors as util.styleText writes it.
type style struct {
	open, close string
	keepClose   bool
}

var styles = map[string]style{
	"underline": {"\x1b[4m", "\x1b[24m", false},
	"red":       {"\x1b[31m", "\x1b[39m", false},
	"yellow":    {"\x1b[33m", "\x1b[39m", false},
	"dim":       {"\x1b[2m", "\x1b[22m", true},
	"bold":      {"\x1b[1m", "\x1b[22m", true},
	"reset":     {"\x1b[0m", "\x1b[0m", false},
}

// received is how Node's ERR_INVALID_ARG_TYPE describes a value.
func received(v *jv) string {
	switch v.kind {
	case kUndefined, kNull:
		return v.toJSString()
	case kString:
		return "type string ('" + v.toJSString() + "')"
	case kNumber, kBool:
		return "type " + v.typeOf() + " (" + v.toJSString() + ")"
	case kBigint:
		return "type bigint (" + v.toJSString() + "n)"
	case kArray:
		return "an instance of Array"
	}
	return "an instance of Object"
}

type styler func(format string, text *jv) ([]uint16, error)

func plain(_ string, text *jv) ([]uint16, error) { return jsString(text), nil }

// validated is util.styleText(format, text) on a stream that is not a terminal.
func validated(_ string, text *jv) ([]uint16, error) {
	if text.kind != kString {
		return nil, errors.New(`TypeError: The "text" argument must be of type string. Received ` + received(text))
	}
	return text.str, nil
}

// colored is util.styleText(format, text, { validateStream: false }).
func colored(format string, text *jv) ([]uint16, error) {
	if text.kind != kString {
		return nil, errors.New(`TypeError: The "text" argument must be of type string. Received ` + received(text))
	}
	st := styles[format]
	openSeq, closeSeq := units(st.open), units(st.close)
	replacement := openSeq
	if st.keepClose {
		replacement = append(slices.Clone(closeSeq), openSeq...)
	}
	s := text.str
	out := slices.Clone(openSeq)
	last := 0
	for idx := indexUnits(s, closeSeq, 0); idx != -1; idx = indexUnits(s, closeSeq, last) {
		after := idx + len(closeSeq)
		if after >= len(s) {
			break
		}
		out = append(out, s[last:idx]...)
		out = append(out, replacement...)
		last = after
	}
	out = append(out, s[last:]...)
	return append(out, closeSeq...), nil
}

// ansi is Node 26's pattern behind util.stripVTControlCharacters.
var ansi = regexp.MustCompile(`(?:\x1b\](?s:.)*?(?:\x07|\x1b\\|\x{9c}))|[\x1b\x{9b}][\[\]()#;?]*(?:\d{1,4}(?:[;:]\d{0,4})*)?[\dA-PR-TZcf-nq-uy=><~]`)

// stringLength is stylish's: the length without VT control sequences.
func stringLength(cell *jv) (float64, error) {
	if cell.kind != kString {
		return 0, typeError("str.includes is not a function")
	}
	s := cell.str
	if slices.Contains(s, 0x1b) || slices.Contains(s, 0x9b) {
		stripped := ansi.ReplaceAllString(string(utf16.Decode(s)), "")
		return float64(len(units(stripped))), nil
	}
	return float64(len(s)), nil
}

// add is JavaScript's a + b.
func add(a, b *jv) *jv {
	prim := func(v *jv) *jv {
		if v.kind == kArray || v.kind == kObject || v.kind == kSpecial {
			return newString(jsString(v))
		}
		return v
	}
	a, b = prim(a), prim(b)
	if a.kind == kString || b.kind == kString {
		return newString(append(slices.Clone(jsString(a)), jsString(b)...))
	}
	return num(a.toNumber() + b.toNumber())
}

func pluralize(word string, count *jv) string {
	if count.kind == kNumber && count.num == 1 {
		return word
	}
	return word + "s"
}

// table is lib/shared/text-table.js with stylish's options: align ["", "r", "l"].
func table(rows [][]*jv) ([]uint16, error) {
	lengths := make([][]float64, len(rows))
	var sizes []float64
	var has []bool
	for r, row := range rows {
		lengths[r] = make([]float64, len(row))
		for i, c := range row {
			n, err := stringLength(c)
			if err != nil {
				return nil, err
			}
			lengths[r][i] = n
		}
	}
	for _, row := range lengths {
		for i, n := range row {
			for len(sizes) <= i {
				sizes = append(sizes, 0)
				has = append(has, false)
			}
			if !has[i] || sizes[i] == 0 || n > sizes[i] {
				sizes[i] = n
				has[i] = true
			}
		}
	}
	var out []uint16
	for r, row := range rows {
		if r > 0 {
			out = append(out, '\n')
		}
		var line []uint16
		for i, c := range row {
			if i > 0 {
				line = append(line, ' ', ' ')
			}
			n := sizes[i] - lengths[r][i]
			var pad []uint16
			for k := 0; k < int(n); k++ {
				pad = append(pad, ' ')
			}
			if i == 1 {
				line = append(append(line, pad...), c.str...)
			} else {
				line = append(append(line, c.str...), pad...)
			}
		}
		end := len(line)
		for end > 0 && isJSSpace(line[end-1]) {
			end--
		}
		out = append(out, line[:end]...)
	}
	return out, nil
}

func isDigit(u uint16) bool { return u >= '0' && u <= '9' }

// dimLocation is `el.replace(/(\d+)\s+(\d+)/u, (m, p1, p2) => styleText("dim", `${p1}:${p2}`))`.
func dimLocation(line []uint16, st styler) ([]uint16, error) {
	for i := 0; i < len(line); i++ {
		if !isDigit(line[i]) {
			continue
		}
		j := i
		for j < len(line) && isDigit(line[j]) {
			j++
		}
		k := j
		for k < len(line) && isJSSpace(line[k]) {
			k++
		}
		if k == j || k >= len(line) || !isDigit(line[k]) {
			continue
		}
		l := k
		for l < len(line) && isDigit(line[l]) {
			l++
		}
		loc := append(append(slices.Clone(line[i:j]), ':'), line[k:l]...)
		dimmed, err := st("dim", newString(loc))
		if err != nil {
			return nil, err
		}
		out := append(slices.Clone(line[:i]), dimmed...)
		return append(out, line[l:]...), nil
	}
	return line, nil
}

// FormatStylish is the port of `formatStylish` (lib/go/report.ts:27).
func FormatStylish(results goany.Value, data goany.Value) (string, error) {
	out, err := formatStylish(decode(results), decode(data))
	if err != nil {
		return "", err
	}
	return string(utf16.Decode(out)), nil
}

func formatStylish(results, data *jv) ([]uint16, error) {
	// data?.color: true colors, false (or another falsy value) leaves the text as it is, and
	// undefined calls util.styleText with validateStream, which refuses a text that is not a
	// string and then asks the stream: not a terminal where the port runs (a pipe or a file),
	// so the text stays plain.
	color := undefinedV
	if data.kind != kUndefined && data.kind != kNull {
		color = data.get("color")
	}
	st := styler(plain)
	switch {
	case color.truthy():
		st = colored
	case color.kind == kUndefined:
		st = validated
	}
	output := []uint16{'\n'}
	errorCount, warningCount := num(0), num(0)
	fixableErrorCount, fixableWarningCount := num(0), num(0)
	summaryColor := "yellow"

	list, err := forEachTarget(results, "results")
	if err != nil {
		return nil, err
	}
	for _, result := range list {
		messages, err := readProp(result, "messages")
		if err != nil {
			return nil, err
		}
		length, err := readProp(messages, "length")
		if err != nil {
			return nil, err
		}
		if length.kind == kNumber && length.num == 0 {
			continue
		}
		errorCount = add(errorCount, result.get("errorCount"))
		warningCount = add(warningCount, result.get("warningCount"))
		fixableErrorCount = add(fixableErrorCount, result.get("fixableErrorCount"))
		fixableWarningCount = add(fixableWarningCount, result.get("fixableWarningCount"))

		path, err := st("underline", result.get("filePath"))
		if err != nil {
			return nil, err
		}
		output = append(append(output, path...), '\n')

		if messages.kind != kArray {
			return nil, typeError("messages.map is not a function")
		}
		rows := make([][]*jv, 0, len(messages.arr))
		for _, message := range messages.arr {
			fatal, err := readProp(message, "fatal")
			if err != nil {
				return nil, err
			}
			var messageType []uint16
			if sev := message.get("severity"); fatal.truthy() || (sev.kind == kNumber && sev.num == 2) {
				if messageType, err = st("red", newString(units("error"))); err != nil {
					return nil, err
				}
				summaryColor = "red"
			} else if messageType, err = st("yellow", newString(units("warning"))); err != nil {
				return nil, err
			}
			messageText := message.get("message")
			length, err := readProp(messageText, "length")
			if err != nil {
				return nil, err
			}
			if messageText.kind == kString && lessThan(num(1), length) {
				s := messageText.str
				if s[len(s)-1] == '.' && s[len(s)-2] != ' ' {
					messageText = newString(s[:len(s)-1])
				}
			}
			orZero := func(v *jv) *jv {
				if v.truthy() {
					return newString(jsString(v))
				}
				return newString([]uint16{'0'})
			}
			ruleCell := newString(nil)
			if ruleID := message.get("ruleId"); ruleID.truthy() {
				dimmed, err := st("dim", ruleID)
				if err != nil {
					return nil, err
				}
				ruleCell = newString(dimmed)
			}
			rows = append(rows, []*jv{
				newString(nil), orZero(message.get("line")), orZero(message.get("column")),
				newString(messageType), messageText, ruleCell,
			})
		}
		tbl, err := table(rows)
		if err != nil {
			return nil, err
		}
		var lines [][]uint16
		for _, line := range splitLines(tbl) {
			dimmed, err := dimLocation(line, st)
			if err != nil {
				return nil, err
			}
			lines = append(lines, dimmed)
		}
		for i, line := range lines {
			if i > 0 {
				output = append(output, '\n')
			}
			output = append(output, line...)
		}
		output = append(output, '\n', '\n')
	}

	total := add(errorCount, warningCount)
	if !lessThan(num(0), total) {
		return nil, nil
	}
	join := func(parts ...*jv) *jv {
		var s []uint16
		for _, p := range parts {
			if p.kind != kUndefined && p.kind != kNull {
				s = append(s, jsString(p)...)
			}
		}
		return newString(s)
	}
	text := func(s string) *jv { return newString(units(s)) }
	summary := join(text("✖ "), total, text(pluralize(" problem", total)), text(" ("),
		errorCount, text(pluralize(" error", errorCount)), text(", "),
		warningCount, text(pluralize(" warning", warningCount)), text(")"))
	bold, err := st("bold", summary)
	if err != nil {
		return nil, err
	}
	line, err := st(summaryColor, newString(bold))
	if err != nil {
		return nil, err
	}
	output = append(append(output, line...), '\n')
	if lessThan(num(0), fixableErrorCount) || lessThan(num(0), fixableWarningCount) {
		fixable := join(text("  "), fixableErrorCount, text(pluralize(" error", fixableErrorCount)), text(" and "),
			fixableWarningCount, text(pluralize(" warning", fixableWarningCount)),
			text(" potentially fixable with the `--fix` option."))
		bold, err := st("bold", fixable)
		if err != nil {
			return nil, err
		}
		line, err := st(summaryColor, newString(bold))
		if err != nil {
			return nil, err
		}
		output = append(append(output, line...), '\n')
	}
	return st("reset", newString(output))
}

func splitLines(s []uint16) [][]uint16 {
	var out [][]uint16
	start := 0
	for i, u := range s {
		if u == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
