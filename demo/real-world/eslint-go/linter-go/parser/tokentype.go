// Ports acorn 8.19.0 (acorn/dist/acorn.js): TokenType, the token types (types$1), keywords,
// TokContext and the token contexts (types), plus acorn-jsx 5.3.2's token types and contexts.

package parser

// tokenType is acorn's TokenType. Types are compared by pointer, as acorn compares objects.
type tokenType struct {
	label      string
	keyword    string
	beforeExpr bool
	startsExpr bool
	isLoop     bool
	isAssign   bool
	prefix     bool
	postfix    bool
	binop      int // 0 when null
}

type ttConf struct {
	keyword                                                   string
	beforeExpr, startsExpr, isLoop, isAssign, prefix, postfix bool
	binop                                                     int
}

func newTT(label string, c ttConf) *tokenType {
	return &tokenType{label: label, keyword: c.keyword, beforeExpr: c.beforeExpr, startsExpr: c.startsExpr,
		isLoop: c.isLoop, isAssign: c.isAssign, prefix: c.prefix, postfix: c.postfix, binop: c.binop}
}

func binopTT(name string, prec int) *tokenType {
	return newTT(name, ttConf{beforeExpr: true, binop: prec})
}

// keywordTypes maps keyword names to their token types (acorn's `keywords`).
var keywordTypes = map[string]*tokenType{}

func kw(name string, c ttConf) *tokenType {
	c.keyword = name
	t := newTT(name, c)
	keywordTypes[name] = t
	return t
}

var (
	beforeExprC = ttConf{beforeExpr: true}
	startsExprC = ttConf{startsExpr: true}
)

var (
	ttNum       = newTT("num", startsExprC)
	ttRegexp    = newTT("regexp", startsExprC)
	ttString    = newTT("string", startsExprC)
	ttName      = newTT("name", startsExprC)
	ttPrivateID = newTT("privateId", startsExprC)
	ttEOF       = newTT("eof", ttConf{})

	ttBracketL        = newTT("[", ttConf{beforeExpr: true, startsExpr: true})
	ttBracketR        = newTT("]", ttConf{})
	ttBraceL          = newTT("{", ttConf{beforeExpr: true, startsExpr: true})
	ttBraceR          = newTT("}", ttConf{})
	ttParenL          = newTT("(", ttConf{beforeExpr: true, startsExpr: true})
	ttParenR          = newTT(")", ttConf{})
	ttComma           = newTT(",", beforeExprC)
	ttSemi            = newTT(";", beforeExprC)
	ttColon           = newTT(":", beforeExprC)
	ttDot             = newTT(".", ttConf{})
	ttQuestion        = newTT("?", beforeExprC)
	ttQuestionDot     = newTT("?.", ttConf{})
	ttArrow           = newTT("=>", beforeExprC)
	ttTemplate        = newTT("template", ttConf{})
	ttInvalidTemplate = newTT("invalidTemplate", ttConf{})
	ttEllipsis        = newTT("...", beforeExprC)
	ttBackQuote       = newTT("`", startsExprC)
	ttDollarBraceL    = newTT("${", ttConf{beforeExpr: true, startsExpr: true})

	ttEq         = newTT("=", ttConf{beforeExpr: true, isAssign: true})
	ttAssign     = newTT("_=", ttConf{beforeExpr: true, isAssign: true})
	ttIncDec     = newTT("++/--", ttConf{prefix: true, postfix: true, startsExpr: true})
	ttPrefix     = newTT("!/~", ttConf{beforeExpr: true, prefix: true, startsExpr: true})
	ttLogicalOR  = binopTT("||", 1)
	ttLogicalAND = binopTT("&&", 2)
	ttBitwiseOR  = binopTT("|", 3)
	ttBitwiseXOR = binopTT("^", 4)
	ttBitwiseAND = binopTT("&", 5)
	ttEquality   = binopTT("==/!=/===/!==", 6)
	ttRelational = binopTT("</>/<=/>=", 7)
	ttBitShift   = binopTT("<</>>/>>>", 8)
	ttPlusMin    = newTT("+/-", ttConf{beforeExpr: true, binop: 9, prefix: true, startsExpr: true})
	ttModulo     = binopTT("%", 10)
	ttStar       = binopTT("*", 10)
	ttSlash      = binopTT("/", 10)
	ttStarstar   = newTT("**", ttConf{beforeExpr: true})
	ttCoalesce   = binopTT("??", 1)

	ttBreak      = kw("break", ttConf{})
	ttCase       = kw("case", beforeExprC)
	ttCatch      = kw("catch", ttConf{})
	ttContinue   = kw("continue", ttConf{})
	ttDebugger   = kw("debugger", ttConf{})
	ttDefault    = kw("default", beforeExprC)
	ttDo         = kw("do", ttConf{isLoop: true, beforeExpr: true})
	ttElse       = kw("else", beforeExprC)
	ttFinally    = kw("finally", ttConf{})
	ttFor        = kw("for", ttConf{isLoop: true})
	ttFunction   = kw("function", startsExprC)
	ttIf         = kw("if", ttConf{})
	ttReturn     = kw("return", beforeExprC)
	ttSwitch     = kw("switch", ttConf{})
	ttThrow      = kw("throw", beforeExprC)
	ttTry        = kw("try", ttConf{})
	ttVar        = kw("var", ttConf{})
	ttConst      = kw("const", ttConf{})
	ttWhile      = kw("while", ttConf{isLoop: true})
	ttWith       = kw("with", ttConf{})
	ttNew        = kw("new", ttConf{beforeExpr: true, startsExpr: true})
	ttThis       = kw("this", startsExprC)
	ttSuper      = kw("super", startsExprC)
	ttClass      = kw("class", startsExprC)
	ttExtends    = kw("extends", beforeExprC)
	ttExport     = kw("export", ttConf{})
	ttImport     = kw("import", startsExprC)
	ttNull       = kw("null", startsExprC)
	ttTrue       = kw("true", startsExprC)
	ttFalse      = kw("false", startsExprC)
	ttIn         = kw("in", ttConf{beforeExpr: true, binop: 7})
	ttInstanceof = kw("instanceof", ttConf{beforeExpr: true, binop: 7})
	ttTypeof     = kw("typeof", ttConf{beforeExpr: true, prefix: true, startsExpr: true})
	ttVoid       = kw("void", ttConf{beforeExpr: true, prefix: true, startsExpr: true})
	ttDelete     = kw("delete", ttConf{beforeExpr: true, prefix: true, startsExpr: true})

	// acorn-jsx's token types.
	ttJsxName     = newTT("jsxName", ttConf{})
	ttJsxText     = newTT("jsxText", ttConf{beforeExpr: true})
	ttJsxTagStart = newTT("jsxTagStart", ttConf{startsExpr: true})
	ttJsxTagEnd   = newTT("jsxTagEnd", ttConf{})
)

// tokContext is acorn's TokContext.
type tokContext struct {
	token         string
	isExpr        bool
	preserveSpace bool
	override      bool // q_tmpl: tryReadTemplateToken
	generator     bool
}

var (
	ctxBStat    = &tokContext{token: "{"}
	ctxBExpr    = &tokContext{token: "{", isExpr: true}
	ctxBTmpl    = &tokContext{token: "${"}
	ctxPStat    = &tokContext{token: "("}
	ctxPExpr    = &tokContext{token: "(", isExpr: true}
	ctxQTmpl    = &tokContext{token: "`", isExpr: true, preserveSpace: true, override: true}
	ctxFStat    = &tokContext{token: "function"}
	ctxFExpr    = &tokContext{token: "function", isExpr: true}
	ctxFExprGen = &tokContext{token: "function", isExpr: true, generator: true}
	ctxFGen     = &tokContext{token: "function", generator: true}

	// acorn-jsx's contexts.
	ctxJsxOTag = &tokContext{token: "<tag"}
	ctxJsxCTag = &tokContext{token: "</tag"}
	ctxJsxExpr = &tokContext{token: "<tag>...</tag>", isExpr: true, preserveSpace: true}
)

// keyword sets (acorn's keywords$1).
var ecma5AndLessKeywords = "break case catch continue debugger default do else finally for function if return switch throw try var while with null true false instanceof typeof void delete new in this"

var reservedWordsLists = map[string]string{
	"3":          "abstract boolean byte char class double enum export extends final float goto implements import int interface long native package private protected public short static super synchronized throws transient volatile",
	"5":          "class enum extends super const export import",
	"6":          "enum",
	"strict":     "implements interface let package private protected public static yield",
	"strictBind": "eval arguments",
}

// wordSet is acorn's wordsRegexp: a set of words.
type wordSet map[string]bool

func wordsSet(words string) wordSet {
	s := wordSet{}
	start := 0
	for i := 0; i <= len(words); i++ {
		if i == len(words) || words[i] == ' ' {
			if i > start {
				s[words[start:i]] = true
			}
			start = i + 1
		}
	}
	return s
}
