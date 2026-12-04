package bridge_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// Ports of rust-anything's tests/state_through_calls.rs: a function that reaches app state (a
// singleton, a static field that changes, the clock) through another function, in its unit or in
// another one, stays in Java or Kotlin with the chain named, and its pure neighbours are bridged.

const pstConfig = `package mini;

public final class Config {
    private static Config sInstance;
    private final String locale, visitor;
    private Config(String locale, String visitor) { this.locale = locale; this.visitor = visitor; }
    public static Config instance() {
        if (sInstance == null) sInstance = new Config("en", "visitor-1");
        return sInstance;
    }
    public String getLocale() { return locale; }
    public String getVisitor() { return visitor; }
}
`

const pstQuery = `package mini;

public final class Query {
    private Query() { }

    public static String getContinuationQuery(String nextPageKey) {
        String continuation = String.format("\"continuation\":\"%s\"", nextPageKey);
        return "{\"context\":{\"client\":{\"hl\":\"" + Config.instance().getLocale()
                + "\",\"visitorData\":\"" + Config.instance().getVisitor() + "\"}}," + continuation + "}";
    }
}
`

const pstLocaleManager = `package mini.common;

public final class LocaleManager {
    private static LocaleManager sInstance;
    public static LocaleManager instance() {
        if (sInstance == null) sInstance = new LocaleManager();
        return sInstance;
    }
    public String getLanguage() { return "en"; }
}
`

const pstAppService = `package mini.common;

public final class AppService {
    private static final AppService INSTANCE = new AppService();
    public static AppService getInstance() { return INSTANCE; }
    public String getVisitorData() { return "visitor-1"; }
}
`

const pstCrossLocaleManager = `package c;

public final class LocaleManager {
    private static LocaleManager sInstance;
    private final String locale;
    private LocaleManager(String locale) { this.locale = locale; }
    public static LocaleManager instance() {
        if (sInstance == null) sInstance = new LocaleManager("en");
        return sInstance;
    }
    public String getLocale() { return locale; }
}
`

const pstCrossPostDataHelper = `package b;

import c.LocaleManager;

public final class PostDataHelper {
    private PostDataHelper() { }
    public static String createQueryTV(String key) {
        return "{\"hl\":\"" + LocaleManager.instance().getLocale() + "\",\"key\":\"" + key + "\"}";
    }
}
`

const pstCrossUnitQuery = `package a;

import b.PostDataHelper;

public final class Query {
    private Query() { }
    public static String getContinuationQuery(String key) {
        return PostDataHelper.createQueryTV(key);
    }
    public static int twice(int n) { return n * 2; }
}
`

const pstTwoStepHelper = `package b;

import c.LocaleManager;

public final class PostDataHelper {
    private PostDataHelper() { }
    public static String language() { return LocaleManager.instance().getLocale(); }
    public static String createQueryTV(String key) {
        return "{\"hl\":\"" + language() + "\",\"key\":\"" + key + "\"}";
    }
}
`

const pstPackageQualifiedQuery = `package a;

public final class Query {
    private Query() { }
    public static String getContinuationQuery(String key) {
        return b.PostDataHelper.createQueryTV(key);
    }
}
`

const pstPureHelper = `package b;

public final class PureHelper {
    private PureHelper() { }
    public static String value() { return "pure"; }
}
`

const pstStatefulHelper = `package b;

import c.LocaleManager;

public final class StatefulHelper {
    private StatefulHelper() { }
    public static String value() { return LocaleManager.instance().getLocale(); }
}
`

const pstCallerOfThePureOne = `package a;

import b.PureHelper;

public final class Query {
    private Query() { }
    public static String run(String key) { return PureHelper.value() + key; }
}
`

const pstPureHelperInA = `package a;

public final class PureHelper {
    private PureHelper() { }
    public static String value() { return "pure"; }
}
`

const pstSameClassOtherPackage = `package b;

import c.LocaleManager;

public final class PureHelper {
    private PureHelper() { }
    public static String value() { return LocaleManager.instance().getLocale(); }
}
`

const pstQualifiedPureCaller = `package q;

public final class Query {
    private Query() { }
    public static String run(String key) { return a.PureHelper.value() + key; }
}
`

const pstKotlinSettings = `package com.example

object Config {
    private var locale = "en"

    @JvmStatic
    fun value(): String = locale
}
`

const pstKotlinQuery = `package com.example.query

import com.example.Config

object Query {
    @JvmStatic
    fun run(key: String): String = Config.value() + key

    @JvmStatic
    fun twice(n: Int): Int = n * 2
}
`

// pstBridge bridges unit of root as `mini-go` and returns the bridged names and "name: reason" of
// those kept (the reference's bridge_unit).
func pstBridge(root string, l core.Lang, unit string) ([]string, []string, error) {
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: unit, Lang: l, Out: filepath.Join(root, "port"), Name: "mini-go"})
	if err != nil {
		return nil, nil, err
	}
	var exports, kept []string
	for _, e := range out.Manifest.Exports {
		exports = append(exports, e.Name)
	}
	for _, k := range out.Manifest.Kept {
		kept = append(kept, k.Name+": "+k.Reason)
	}
	return exports, kept, nil
}

func pstUnit(t *testing.T, root string, l core.Lang, id string) analyze.UnitReport {
	t.Helper()
	report, err := analyze.Run(root, analyze.Options{Lang: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range report.Units {
		if strings.TrimSuffix(u.ID, "/") == id {
			return u
		}
	}
	t.Fatalf("no unit %s in %v", id, report.Units)
	return analyze.UnitReport{}
}

func pstWant(t *testing.T, exports, kept []string, err error, wantExports, wantKept []string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(exports, wantExports) {
		t.Errorf("bridged %v, want %v (kept %v)", exports, wantExports, kept)
	}
	if wantKept != nil && !slices.Equal(kept, wantKept) {
		t.Errorf("kept\n %q\nwant\n %q", kept, wantKept)
	}
}

func TestParityAFunctionThatReachesAppStateThroughAnotherStaysInJava(t *testing.T) {
	root := pbrFolder(t, map[string]string{"mini/Config.java": pstConfig, "mini/Query.java": pstQuery})
	_, _, err := pstBridge(root, core.LangJava, "mini")
	if err == nil {
		t.Fatal("bridge took a unit whose every export reaches app state")
	}
	for _, want := range []string{"instance (uses the class `Config`)", "getContinuationQuery (reads app state (`Config.instance`))"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in: %v", want, err)
		}
	}
	if u := pstUnit(t, root, core.LangJava, "mini"); u.Bridgeable != 0 {
		t.Errorf("analyze counts %d bridgeable", u.Bridgeable)
	}
}

func TestParityTheChainIsFollowedAndThePureRestIsBridged(t *testing.T) {
	query := `package mini;

public final class Query {
    public static String getContinuationQuery(String nextPageKey) {
        return Config.instance().getLocale() + nextPageKey;
    }
    public static String page(String key) { return "page:" + getContinuationQuery(key); }
    public static int twice(int n) { return n * 2; }
}
`
	root := pbrFolder(t, map[string]string{"mini/Config.java": pstConfig, "mini/Query.java": query})
	exports, kept, err := pstBridge(root, core.LangJava, "mini")
	pstWant(t, exports, kept, err, []string{"twice"}, []string{
		"instance: uses the class `Config`",
		"getContinuationQuery: reads app state (`Config.instance`)",
		"page: calls `Query.getContinuationQuery`, which reads app state (`Config.instance`)",
	})
}

func TestParityACallToAFunctionKeptForItsSignatureAloneDoesNotKeepTheCaller(t *testing.T) {
	source := `package mini;

public final class Pad {
    public static String pad(String s, int n) { return s; }
    public static String pad(String s) { return pad(s, 8); }
    public static String title(String s) { return pad(s).toUpperCase(); }
}
`
	root := pbrFolder(t, map[string]string{"mini/Pad.java": source})
	exports, kept, err := pstBridge(root, core.LangJava, "mini")
	pstWant(t, exports, kept, err, []string{"title"}, []string{"pad: " + lang.Overloaded})
}

func TestParityAKotlinFunctionThatReachesAnObjectThroughAnotherStaysInKotlin(t *testing.T) {
	config := "package mini\n\nclass Config(val locale: String)\n\nobject Settings {\n    @JvmStatic\n    fun instance(): Config { return Config(\"en\") }\n}\n"
	query := "package mini\n\nfun continuationQuery(key: String): String {\n    return Settings.instance().locale + key\n}\n\n" +
		"fun twice(n: Int): Int {\n    return n * 2\n}\n"
	root := pbrFolder(t, map[string]string{"mini/Config.kt": config, "mini/Query.kt": query})
	exports, kept, err := pstBridge(root, core.LangKotlin, "mini")
	pstWant(t, exports, kept, err, []string{"twice"}, []string{
		"instance: uses the class `Config`",
		"continuationQuery: reads app state (`Settings.instance`)",
	})
}

func TestParityAFunctionThatReadsASingletonOfAnotherUnitStaysInJava(t *testing.T) {
	query := `package mini.search;

import mini.common.AppService;
import mini.common.LocaleManager;

public final class Query {
    public static String getContinuationQuery(String nextPageKey) {
        String continuation = String.format("\"continuation\":\"%s\"", nextPageKey);
        return LocaleManager.instance().getLanguage() + continuation;
    }
    public static String visitor(String key) { return AppService.getInstance().getVisitorData() + key; }
    public static String page(String key) { return "page:" + getContinuationQuery(key); }
    public static int twice(int n) { return n * 2; }
}
`
	root := pbrFolder(t, map[string]string{"mini/common/LocaleManager.java": pstLocaleManager,
		"mini/common/AppService.java": pstAppService, "mini/search/Query.java": query})
	exports, kept, err := pstBridge(root, core.LangJava, "mini/search")
	pstWant(t, exports, kept, err, []string{"twice"}, []string{
		"getContinuationQuery: reads app state (`LocaleManager.instance`)",
		"visitor: reads app state (`AppService.getInstance`)",
		"page: calls `Query.getContinuationQuery`, which reads app state (`LocaleManager.instance`)",
	})
	readme, _ := os.ReadFile(filepath.Join(root, "port", "README.md"))
	for _, want := range []string{"## Kept in Java", "- `getContinuationQuery` (`mini/search/Query.java:7`): reads app state (`LocaleManager.instance`)"} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("README.md lacks %q:\n%s", want, readme)
		}
	}
	u := pstUnit(t, root, core.LangJava, "mini/search")
	if u.Bridgeable != 1 {
		t.Errorf("analyze counts %d bridgeable, want 1", u.Bridgeable)
	}
	i := slices.IndexFunc(u.Risks, func(r analyze.RiskReport) bool { return r.Risk == risks.AppState })
	if i < 0 || u.Risks[i].Count != 2 {
		t.Errorf("the plan's app-state risk is not counted twice: %+v", u.Risks)
	}
}

func TestParityAFunctionThatReadsAStaticFieldThatChangesStaysInJava(t *testing.T) {
	counter := `package mini;

public final class Counter {
    private static int sCount;
    private static final int LIMIT = 10;
    public static int next() { return ++sCount; }
    public static int peek() { return Counter.sCount; }
    public static int limit(int n) { return Math.min(n, LIMIT); }
    public static int shadow(int sCount) { return sCount + 1; }
    public static long now() { return System.currentTimeMillis(); }
    public static String stamped(String key) { return key + now(); }
}
`
	root := pbrFolder(t, map[string]string{"mini/Counter.java": counter})
	exports, kept, err := pstBridge(root, core.LangJava, "mini")
	pstWant(t, exports, kept, err, []string{"limit", "shadow"}, []string{
		"next: reads app state (the static field `sCount`)",
		"peek: reads app state (the static field `sCount`)",
		"now: reads the clock (`System.currentTimeMillis`)",
		"stamped: calls `Counter.now`, which reads the clock (`System.currentTimeMillis`)",
	})
}

func TestParityAKotlinFunctionThatReadsASingletonOfAnotherUnitStaysInKotlin(t *testing.T) {
	query := "package mini.search\n\nimport mini.common.LocaleManager\n\n" +
		"fun continuationQuery(key: String): String {\n    return LocaleManager.getInstance().language + key\n}\n\n" +
		"fun twice(n: Int): Int {\n    return n * 2\n}\n"
	root := pbrFolder(t, map[string]string{"mini/common/LocaleManager.java": pstLocaleManager, "mini/search/Query.kt": query})
	exports, kept, err := pstBridge(root, core.LangKotlin, "mini/search")
	pstWant(t, exports, kept, err, []string{"twice"}, []string{"continuationQuery: reads app state (`LocaleManager.getInstance`)"})
}

func TestParityACallToAFunctionThatReturnsAnObjectNamesTheChain(t *testing.T) {
	query := `package mini;

public final class Query {
    public static Config load() { return null; }
    public static String locale(String key) { return load().getLocale() + key; }
}
`
	root := pbrFolder(t, map[string]string{"mini/Config.java": pstConfig, "mini/Query.java": query})
	_, _, err := pstBridge(root, core.LangJava, "mini")
	if err == nil || !strings.Contains(err.Error(), "locale (calls `Query.load`, which uses the class `Config`)") {
		t.Errorf("%v", err)
	}
}

func TestParityAHelperInAnotherUnitCarriesTheStateItReads(t *testing.T) {
	root := pbrFolder(t, map[string]string{"a/Query.java": pstCrossUnitQuery, "b/PostDataHelper.java": pstCrossPostDataHelper,
		"c/LocaleManager.java": pstCrossLocaleManager})
	exports, kept, err := pstBridge(root, core.LangJava, "a")
	pstWant(t, exports, kept, err, []string{"twice"}, nil)
	reason := strings.Join(kept, " | ")
	for _, want := range []string{"calls `PostDataHelper.createQueryTV`", "`LocaleManager.instance`"} {
		if !strings.Contains(reason, want) {
			t.Errorf("the reason lacks %q: %s", want, reason)
		}
	}
	if u := pstUnit(t, root, core.LangJava, "a"); u.Bridgeable != 1 {
		t.Errorf("analyze counts %d bridgeable, bridge 1", u.Bridgeable)
	}
}

func TestParityAHelperReachesStateThroughItsOwnCallsAndAPackageQualifiedName(t *testing.T) {
	root := pbrFolder(t, map[string]string{"a/Query.java": pstPackageQualifiedQuery, "b/PostDataHelper.java": pstTwoStepHelper,
		"c/LocaleManager.java": pstCrossLocaleManager})
	_, _, err := pstBridge(root, core.LangJava, "a")
	if err == nil {
		t.Fatal("bridge took a unit whose only export reaches app state")
	}
	for _, want := range []string{"calls `b.PostDataHelper.createQueryTV`", "which calls `PostDataHelper.language`", "LocaleManager.instance"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in: %v", want, err)
		}
	}
}

func TestParityASameNamedMethodOfAnotherClassDoesNotBlockTheCaller(t *testing.T) {
	root := pbrFolder(t, map[string]string{"a/Query.java": pstCallerOfThePureOne, "b/PureHelper.java": pstPureHelper,
		"b/StatefulHelper.java": pstStatefulHelper, "c/LocaleManager.java": pstCrossLocaleManager})
	exports, kept, err := pstBridge(root, core.LangJava, "a")
	pstWant(t, exports, kept, err, []string{"run"}, []string{})
}

func TestParityAPackageQualifiedCallDoesNotMatchAClassInAnotherPackage(t *testing.T) {
	root := pbrFolder(t, map[string]string{"q/Query.java": pstQualifiedPureCaller, "a/PureHelper.java": pstPureHelperInA,
		"b/PureHelper.java": pstSameClassOtherPackage, "c/LocaleManager.java": pstCrossLocaleManager})
	exports, kept, err := pstBridge(root, core.LangJava, "q")
	pstWant(t, exports, kept, err, []string{"run"}, []string{})
}

// a_kotlin_object_member_in_another_file_is_matched_by_its_declaring_object: the reference asks
// its bridge's helpers directly; here the unit is bridged and the kept reason is read.
func TestParityAKotlinObjectMemberInAnotherFileIsMatchedByItsDeclaringObject(t *testing.T) {
	root := pbrFolder(t, map[string]string{"settings/Settings.kt": pstKotlinSettings, "query/Query.kt": pstKotlinQuery})
	exports, kept, err := pstBridge(root, core.LangKotlin, "query/Query.kt")
	pstWant(t, exports, kept, err, []string{"twice"}, nil)
	if len(kept) != 1 || !strings.HasPrefix(kept[0], "run: calls `Config.value`, which ") {
		t.Errorf("kept %q", kept)
	}
}
