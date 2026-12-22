package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/gate"
)

// gateReview holds the options of `gate` for a review (compare with a commit, accept a lost
// baseline) and for a port written by hand. They are here and not in cmd_gate.go so that the two
// grow apart.
type gateReview struct {
	base            string
	acceptTrust     []string
	missingBaseline string
	build           string
}

// gateReviewFlags are the names, for the modes of `gate` that check nothing.
var gateReviewFlags = []string{"base", "accept-trust-changes", "accept-missing-baseline", "build"}

func (r *gateReview) register(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&r.base, "base", "", "also compare what the gate checks with this commit, branch or tag (read from git's objects; nothing is checked out) and fail on each change that makes it easier to pass or changes what it compares with")
	f.StringArrayVar(&r.acceptTrust, "accept-trust-changes", nil, "the SHA-256 `gate --base` printed under its list, once you have read each line; repeatable, and it stops counting when the list changes")
	f.StringVar(&r.missingBaseline, "accept-missing-baseline", "", "the tests baseline (.go-anything/tests.json) is gone although the last gate here had it, and why; the reason goes into the audit log")
	f.StringVar(&r.build, "build", "", "for a port written by hand at go/ (no go-anything.json) with recorded cases in go/app-cases: the command that runs its build, replayed against every case; the build of the last full `app replay --build` that passed when omitted")
}

// apply checks the options and puts them into opts.
func (r *gateReview) apply(cmd *cobra.Command, opts *gate.Options) error {
	if cmd.Flags().Changed("base") && r.base == "" {
		return errors.New("--base needs a commit, branch or tag")
	}
	if len(r.acceptTrust) > 0 && r.base == "" {
		return errors.New("--accept-trust-changes needs --base: it accepts the list that comparison prints")
	}
	for _, text := range r.acceptTrust {
		digest, err := gate.ParseTrustDigest(text)
		if err != nil {
			return err
		}
		opts.AcceptTrustChanges = append(opts.AcceptTrustChanges, digest)
	}
	if cmd.Flags().Changed("accept-missing-baseline") {
		if err := gate.CheckMissingBaselineReason(r.missingBaseline); err != nil {
			return err
		}
	}
	opts.Base, opts.AcceptMissingBaseline, opts.Build = r.base, r.missingBaseline, r.build
	return nil
}
