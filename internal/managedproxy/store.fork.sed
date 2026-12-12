# Community fork: the hooks in store.go, as edits CI can re-apply when an
# upstream release changes the lines around them (fork-release.yml takes
# upstream's store.go, runs `sed -f` with this file, and builds the package).
# Each hook renames one upstream function; direct.go defines the old name as
# a wrapper that adds or removes the built-in direct source.
s/^func parseStore(b \[\]byte, missing bool) (Store, error) {$/func parseUpstreamStore(b []byte, missing bool) (Store, error) {/
s/^func (s Store) Save(profile string) error {$/func (s Store) saveUpstream(profile string) error {/
