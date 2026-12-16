package ecosystems

import "github.com/ANicholasson/sweep-cli/internal/domain"

func init() {
	add(domain.Ecosystem{
		Name: "yarn",
		Rules: []domain.Rule{
			{
				Kind:   domain.Cache,
				Reason: "yarn installs it again from the lockfile.",
				Where:  domain.InProject{Manifest: "package.json", Candidate: ".yarn/cache"},
			},
			{
				Kind:   domain.Cache,
				Reason: "yarn downloads again whatever a later install needs.",
				Where: domain.InSharedCache{
					Linux:   ".cache/yarn",
					MacOS:   "Library/Caches/Yarn",
					Windows: "AppData/Local/Yarn/Cache",
				},
			},
		},
	})
}
