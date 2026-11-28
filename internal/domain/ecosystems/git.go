package ecosystems

import "github.com/ANicholasson/sweep-cli/internal/domain"

func init() {
	add(domain.Ecosystem{
		Name: "Git",
		Rules: []domain.Rule{
			{
				Kind:   domain.Worktree,
				Reason: "Nothing in it is uncommitted or untracked, and its commits are on a branch or a remote.",
				Where:  domain.LinkedWorktree{},
			},
		},
	})
}
