package security

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const maxLogScanBytes = 16 << 20 // 16 MiB cap per local log file

// --- 10. log_redaction ---

const goFixLogRedaction = `Redact Authorization, Cookie, and secret fields before writing logs using slog.HandlerOptions.ReplaceAttr:
  logger := slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{
      ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
          switch strings.ToLower(a.Key) {
          case "authorization", "cookie", "token", "secret", "password":
              return slog.String(a.Key, "[REDACTED]")
          }
          return a
      },
  }))`

type canaryLeakSummary struct {
	Matches int
	Hits    []string // e.g. "app.log:14" (never raw line text or canary value)
}

func scanLogsForCanary(paths []string, canary string) (canaryLeakSummary, error) {
	var out canaryLeakSummary
	escaped := url.QueryEscape(canary)
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return out, &MissingPrereqError{Reason: fmt.Sprintf("log file %q unavailable: %v", p, err)}
		}
		if info.IsDir() {
			return out, &MissingPrereqError{Reason: fmt.Sprintf("log path %q is a directory, expected a regular file", p)}
		}
		f, err := os.Open(p)
		if err != nil {
			return out, &MissingPrereqError{Reason: fmt.Sprintf("open log file %q: %v", p, err)}
		}
		scanner := bufio.NewScanner(io.LimitReader(f, maxLogScanBytes))
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		lineNo := 0
		base := filepath.Base(p)
		for scanner.Scan() {
			lineNo++
			line := scanner.Text()
			if strings.Contains(line, canary) || (escaped != canary && strings.Contains(line, escaped)) {
				out.Matches++
				if len(out.Hits) < 5 {
					out.Hits = append(out.Hits, base+":"+strconv.Itoa(lineNo))
				}
			}
		}
		scanErr := scanner.Err()
		_ = f.Close()
		if scanErr != nil {
			return out, &MissingPrereqError{Reason: fmt.Sprintf("scan log file %q: %v", p, scanErr)}
		}
	}
	return out, nil
}

func runLogRedaction(ctx context.Context, cfg *LogRedactionConfig, orig, port *targetRunner, lookupEnv func(string) (string, bool)) (CheckResult, error) {
	if cfg == nil || len(cfg.Canaries) == 0 || len(cfg.Steps) == 0 {
		return notCheckedResult(CheckLogRedaction, "log_redaction requires at least one canary and one step"), nil
	}
	if len(cfg.OriginalLogs) == 0 || len(cfg.PortLogs) == 0 {
		return notCheckedResult(CheckLogRedaction, "log_redaction requires both original_logs and port_logs paths"), nil
	}
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}

	resolved := make(map[string]string, len(cfg.Canaries))
	canaryHashes := make(map[string]string, len(cfg.Canaries))
	var missing []string
	for _, c := range cfg.Canaries {
		if c.Name == "" {
			continue
		}
		var val string
		if c.Env != "" {
			v, ok := lookupEnv(c.Env)
			if !ok || strings.TrimSpace(v) == "" {
				missing = append(missing, c.Env)
				continue
			}
			val = v
		} else if c.Value != "" {
			val = c.Value
		} else {
			missing = append(missing, c.Name)
			continue
		}
		resolved[c.Name] = val
		sum := sha256.Sum256([]byte(val))
		canaryHashes[c.Name] = shortHash(hex.EncodeToString(sum[:]))
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return notCheckedResult(CheckLogRedaction, fmt.Sprintf("missing canary value(s) or env var(s): %s", strings.Join(missing, ", "))), nil
	}

	// Verify log files exist before sending requests so typos fail fast as not_checked.
	for _, p := range append(append([]string(nil), cfg.OriginalLogs...), cfg.PortLogs...) {
		if info, err := os.Stat(p); err != nil || info.IsDir() {
			return notCheckedResult(CheckLogRedaction, fmt.Sprintf("log file %q is missing or not a regular file", p)), nil
		}
	}

	orig.canaries = resolved
	port.canaries = resolved

	for _, s := range cfg.Steps {
		if _, err := orig.doStep(ctx, s, nil, nil); err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckLogRedaction, err.Error()), nil
		}
		if _, err := port.doStep(ctx, s, nil, nil); err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckLogRedaction, err.Error()), nil
		}
	}

	var findings []Finding
	for _, c := range cfg.Canaries {
		val := resolved[c.Name]
		oLeak, err := scanLogsForCanary(cfg.OriginalLogs, val)
		if err != nil {
			return notCheckedResult(CheckLogRedaction, err.Error()), nil
		}
		pLeak, err := scanLogsForCanary(cfg.PortLogs, val)
		if err != nil {
			return notCheckedResult(CheckLogRedaction, err.Error()), nil
		}
		origDesc := fmt.Sprintf("canary_sha256=%s len=%d leaks=%d", canaryHashes[c.Name], len(val), oLeak.Matches)
		if len(oLeak.Hits) > 0 {
			origDesc += fmt.Sprintf(" at=%v", oLeak.Hits)
		}
		portDesc := fmt.Sprintf("canary_sha256=%s len=%d leaks=%d", canaryHashes[c.Name], len(val), pLeak.Matches)
		if len(pLeak.Hits) > 0 {
			portDesc += fmt.Sprintf(" at=%v", pLeak.Hits)
		}

		f := Finding{
			Check:    CheckLogRedaction,
			Case:     c.Name,
			Original: origDesc,
			Port:     portDesc,
		}
		switch {
		case oLeak.Matches == 0 && pLeak.Matches > 0:
			f.Status = StatusRegression
			f.Summary = fmt.Sprintf("port leaked canary %q (%d match(es) in logs) while original redacted it", c.Name, pLeak.Matches)
			f.GoFix = goFixLogRedaction
		case oLeak.Matches > 0 && pLeak.Matches == 0:
			f.Status = StatusStricter
			f.Summary = fmt.Sprintf("port redacted canary %q while original leaked it (%d match(es))", c.Name, oLeak.Matches)
		case oLeak.Matches > 0 && pLeak.Matches > 0:
			f.Status = StatusShared
			f.Summary = fmt.Sprintf("both original (%d) and port (%d) leaked canary %q in logs", oLeak.Matches, pLeak.Matches, c.Name)
			f.GoFix = goFixLogRedaction
		default:
			f.Status = StatusPass
			f.Summary = fmt.Sprintf("canary %q redacted in both original and port logs", c.Name)
		}
		findings = append(findings, f)
	}
	return aggregateFindings(CheckLogRedaction, findings, goFixLogRedaction), nil
}

// --- 11. release_integrity ---

const goFixReleaseIntegrity = `Build release artifacts into a clean staging directory with strict modes (0755 for binaries, 0644 for data/archives) and regenerate SHA256SUMS over every shipped file:
  // Avoid 0o002 (world-writable) and setuid/setgid bits, remove stray files,
  // then write "<sha256>  <relpath>" for every file into SHA256SUMS.`

type releaseAudit struct {
	DirPresent      bool
	ManifestMissing bool
	ManifestErrors  []string
	CheckedFiles    int
	MissingFiles    []string
	MismatchedFiles []string
	UnexpectedFiles []string
	UnsafePerms     []string
}

func auditReleaseDir(dir, manifestName string, allowExtra []string) (releaseAudit, error) {
	var out releaseAudit
	info, err := os.Stat(dir)
	if err != nil {
		return out, &MissingPrereqError{Reason: fmt.Sprintf("release directory %q unavailable: %v", dir, err)}
	}
	if !info.IsDir() {
		return out, &MissingPrereqError{Reason: fmt.Sprintf("release path %q is not a directory", dir)}
	}
	out.DirPresent = true

	if manifestName == "" {
		manifestName = "SHA256SUMS"
	}
	manifestPath := filepath.Join(dir, manifestName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			out.ManifestMissing = true
			return out, nil
		}
		return out, &MissingPrereqError{Reason: fmt.Sprintf("read manifest %q: %v", manifestPath, err)}
	}

	expected := make(map[string]string)
	for idx, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Standard sha256sum format: "<64-hex>  <path>" or "<64-hex> *<path>"
		fields := strings.Fields(line)
		if len(fields) < 2 {
			out.ManifestErrors = append(out.ManifestErrors, fmt.Sprintf("line %d: malformed entry", idx+1))
			continue
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != 64 {
			out.ManifestErrors = append(out.ManifestErrors, fmt.Sprintf("line %d: invalid sha256 length %d", idx+1, len(sum)))
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			out.ManifestErrors = append(out.ManifestErrors, fmt.Sprintf("line %d: non-hex digest", idx+1))
			continue
		}
		rel := strings.TrimPrefix(line[len(fields[0]):], " ")
		rel = strings.TrimLeft(rel, " ")
		rel = strings.TrimPrefix(rel, "*")
		rel = strings.TrimPrefix(rel, "./")
		clean := filepath.ToSlash(filepath.Clean(rel))
		if filepath.IsAbs(rel) || clean == ".." || strings.HasPrefix(clean, "../") || clean == "." {
			out.ManifestErrors = append(out.ManifestErrors, fmt.Sprintf("line %d: unsafe relative path %q", idx+1, rel))
			continue
		}
		expected[clean] = sum
	}
	if len(expected) == 0 && len(out.ManifestErrors) == 0 {
		out.ManifestErrors = append(out.ManifestErrors, "manifest lists zero files")
	}

	allowed := map[string]bool{filepath.ToSlash(filepath.Clean(manifestName)): true}
	for _, ex := range allowExtra {
		allowed[filepath.ToSlash(filepath.Clean(strings.TrimPrefix(ex, "./")))] = true
	}

	// Verify listed files and hashes.
	listedKeys := make([]string, 0, len(expected))
	for rel := range expected {
		listedKeys = append(listedKeys, rel)
	}
	sort.Strings(listedKeys)
	for _, rel := range listedKeys {
		wantSum := expected[rel]
		full := filepath.Join(dir, filepath.FromSlash(rel))
		fi, err := os.Lstat(full)
		if err != nil {
			out.MissingFiles = append(out.MissingFiles, rel)
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			out.MismatchedFiles = append(out.MismatchedFiles, rel+" (not regular file)")
			continue
		}
		gotSum, err := hashFileSHA256(full)
		if err != nil {
			out.MismatchedFiles = append(out.MismatchedFiles, rel+" (unreadable)")
			continue
		}
		out.CheckedFiles++
		if gotSum != wantSum {
			out.MismatchedFiles = append(out.MismatchedFiles, fmt.Sprintf("%s (want=%s got=%s)", rel, shortHash(wantSum), shortHash(gotSum)))
		}
	}

	// Walk directory to detect unexpected files and unsafe permissions.
	walkErr := filepath.Walk(dir, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(filepath.Clean(rel))
		mode := fi.Mode()
		if mode.Perm()&0o002 != 0 {
			out.UnsafePerms = append(out.UnsafePerms, fmt.Sprintf("%s (mode=%04o world-writable)", slash, mode.Perm()))
		}
		if mode&(os.ModeSetuid|os.ModeSetgid) != 0 {
			out.UnsafePerms = append(out.UnsafePerms, fmt.Sprintf("%s (setuid/setgid)", slash))
		}
		if fi.IsDir() {
			return nil
		}
		if _, inManifest := expected[slash]; !inManifest && !allowed[slash] {
			out.UnexpectedFiles = append(out.UnexpectedFiles, slash)
		}
		return nil
	})
	if walkErr != nil {
		return out, &MissingPrereqError{Reason: fmt.Sprintf("walk release directory %q: %v", dir, walkErr)}
	}

	sort.Strings(out.MissingFiles)
	sort.Strings(out.MismatchedFiles)
	sort.Strings(out.UnexpectedFiles)
	sort.Strings(out.UnsafePerms)
	return out, nil
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func compareReleaseDefect(caseName string, origBad, portBad bool, hasOrig bool, origDesc, portDesc, defectMsg string) Finding {
	f := Finding{
		Check:    CheckReleaseIntegrity,
		Case:     caseName,
		Original: origDesc,
		Port:     portDesc,
	}
	if !hasOrig {
		if portBad {
			f.Status = StatusRegression
			f.Summary = "port release failed " + caseName + ": " + defectMsg
			f.GoFix = goFixReleaseIntegrity
		} else {
			f.Status = StatusPass
			f.Summary = "port release passed " + caseName
		}
		return f
	}
	switch {
	case !origBad && portBad:
		f.Status = StatusRegression
		f.Summary = "port release regressed on " + caseName + ": " + defectMsg
		f.GoFix = goFixReleaseIntegrity
	case origBad && !portBad:
		f.Status = StatusStricter
		f.Summary = "port release is stricter than original on " + caseName
	case origBad && portBad:
		f.Status = StatusShared
		f.Summary = "both original and port release share defect on " + caseName + ": " + defectMsg
		f.GoFix = goFixReleaseIntegrity
	default:
		f.Status = StatusPass
		f.Summary = "both original and port release passed " + caseName
	}
	return f
}

func runReleaseIntegrity(cfg *ReleaseIntegrityConfig) (CheckResult, error) {
	if cfg == nil || strings.TrimSpace(cfg.PortDir) == "" {
		return notCheckedResult(CheckReleaseIntegrity, "release_integrity requires port_dir"), nil
	}
	portAudit, err := auditReleaseDir(cfg.PortDir, cfg.ManifestName, cfg.AllowExtra)
	if err != nil {
		return notCheckedResult(CheckReleaseIntegrity, err.Error()), nil
	}

	hasOrig := strings.TrimSpace(cfg.OriginalDir) != ""
	var origAudit releaseAudit
	if hasOrig {
		origAudit, err = auditReleaseDir(cfg.OriginalDir, cfg.ManifestName, cfg.AllowExtra)
		if err != nil {
			return notCheckedResult(CheckReleaseIntegrity, err.Error()), nil
		}
	}

	var findings []Finding

	// 1. Manifest presence & syntax
	origManifestBad := hasOrig && (origAudit.ManifestMissing || len(origAudit.ManifestErrors) > 0)
	portManifestBad := portAudit.ManifestMissing || len(portAudit.ManifestErrors) > 0
	origMDesc := "not_configured"
	if hasOrig {
		origMDesc = fmt.Sprintf("missing=%t errors=%d", origAudit.ManifestMissing, len(origAudit.ManifestErrors))
	}
	portMDesc := fmt.Sprintf("missing=%t errors=%d", portAudit.ManifestMissing, len(portAudit.ManifestErrors))
	manifestMsg := "SHA256SUMS missing or malformed"
	if len(portAudit.ManifestErrors) > 0 {
		manifestMsg = strings.Join(portAudit.ManifestErrors, "; ")
	}
	findings = append(findings, compareReleaseDefect("manifest", origManifestBad, portManifestBad, hasOrig, origMDesc, portMDesc, manifestMsg))

	// 2. Checksum matches & missing listed files
	origSumBad := hasOrig && (len(origAudit.MissingFiles) > 0 || len(origAudit.MismatchedFiles) > 0)
	portSumBad := len(portAudit.MissingFiles) > 0 || len(portAudit.MismatchedFiles) > 0
	origSDesc := "not_configured"
	if hasOrig {
		origSDesc = fmt.Sprintf("checked=%d missing=%d mismatched=%d", origAudit.CheckedFiles, len(origAudit.MissingFiles), len(origAudit.MismatchedFiles))
	}
	portSDesc := fmt.Sprintf("checked=%d missing=%d mismatched=%d", portAudit.CheckedFiles, len(portAudit.MissingFiles), len(portAudit.MismatchedFiles))
	var sumParts []string
	if len(portAudit.MissingFiles) > 0 {
		sumParts = append(sumParts, "missing="+strings.Join(portAudit.MissingFiles, ","))
	}
	if len(portAudit.MismatchedFiles) > 0 {
		sumParts = append(sumParts, "mismatched="+strings.Join(portAudit.MismatchedFiles, ","))
	}
	findings = append(findings, compareReleaseDefect("checksums", origSumBad, portSumBad, hasOrig, origSDesc, portSDesc, strings.Join(sumParts, "; ")))

	// 3. Unexpected files
	origUnexpBad := hasOrig && len(origAudit.UnexpectedFiles) > 0
	portUnexpBad := len(portAudit.UnexpectedFiles) > 0
	origUDesc := "not_configured"
	if hasOrig {
		origUDesc = fmt.Sprintf("unexpected=%d", len(origAudit.UnexpectedFiles))
	}
	portUDesc := fmt.Sprintf("unexpected=%d files=%v", len(portAudit.UnexpectedFiles), portAudit.UnexpectedFiles)
	findings = append(findings, compareReleaseDefect("unexpected_files", origUnexpBad, portUnexpBad, hasOrig, origUDesc, portUDesc, strings.Join(portAudit.UnexpectedFiles, ", ")))

	// 4. Permissions
	origPermBad := hasOrig && len(origAudit.UnsafePerms) > 0
	portPermBad := len(portAudit.UnsafePerms) > 0
	origPDesc := "not_configured"
	if hasOrig {
		origPDesc = fmt.Sprintf("unsafe_perms=%d", len(origAudit.UnsafePerms))
	}
	portPDesc := fmt.Sprintf("unsafe_perms=%d issues=%v", len(portAudit.UnsafePerms), portAudit.UnsafePerms)
	findings = append(findings, compareReleaseDefect("permissions", origPermBad, portPermBad, hasOrig, origPDesc, portPDesc, strings.Join(portAudit.UnsafePerms, ", ")))

	return aggregateFindings(CheckReleaseIntegrity, findings, goFixReleaseIntegrity), nil
}
