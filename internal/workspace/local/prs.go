package local

// PRLister lists the open pull requests of the folders a host serves. F13
// fills it (NewPRLister, Summary, PRMinInterval); until then Options.PRs is
// nil and every PRSummary is "off".
type PRLister struct{}
