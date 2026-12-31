## Summary

<!-- Briefly explain what changed and why. Use "Fixes #<issue>" when closing an issue. -->

## Verification

- [ ] `go build -o bin/nlsh ./cmd/nlsh`
- [ ] `go vet ./...`
- [ ] `go test -race ./...`
- [ ] `zsh test/widget_test.zsh`
- [ ] `golangci-lint run ./...` (v2.15, same as CI)
- [ ] Zero external Go dependencies added (`go.mod` remains stdlib-only)
- [ ] Safety invariants preserved (`LocalRisk` never lowers risk; type-ahead drain and `danger` `Enter` + `y` confirmation unchanged)
