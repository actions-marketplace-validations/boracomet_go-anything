package obligations_test

import (
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// Port of the environment tests of the reference's tests/obligations_surface.rs.

func TestTheEnvironmentIsReadThroughEveryWayOfReachingProcessEnvAcrossFiles(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": `{"name":"t","version":"1.0.0"}`,
		"src/a.ts":     "const { env } = process;\nexport const port = env.PORT;\n",
		"src/b.ts":     "import { env } from 'node:process';\nexport const host = env.HOST;\n",
		"src/c.ts":     "import proc from 'process';\nexport const mode = proc.env.MODE;\n",
		"src/d.ts":     "const e = process.env;\nexport function region() { return e.REGION; }\n",
	}), core.LangTS)
	eqIDs(t, ids(l, obligations.Env), []string{"env:HOST", "env:MODE", "env:PORT", "env:REGION"}, "env")
	if state(l, obligations.Env) != obligations.Enumerated {
		t.Errorf("env is %s: %v", state(l, obligations.Env), sitePairs(l, obligations.Env))
	}
}

func TestAnEnvironmentLibraryWithoutADetectorKeepsTheFamilyFromComplete(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json":  `{"name":"t","version":"1.0.0"}`,
		"src/config.ts": "import { cleanEnv, str } from 'envalid';\nexport const config = cleanEnv(process.env, { API_KEY: str() });\n",
	}), core.LangTS)
	if !state(l, obligations.Env).IsOpen() {
		t.Errorf("env is %s", state(l, obligations.Env))
	}
	if !anyContains(sitePairs(l, obligations.Env), "environment is read through envalid, which has no detector") {
		t.Errorf("sites: %v", sitePairs(l, obligations.Env))
	}
}
