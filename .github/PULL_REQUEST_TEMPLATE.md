## Summary

<!-- Explain what this pull request changes and why. -->

## Related Issue

<!-- Closes #123 (if applicable) -->

## Type of Change

- [ ] Bug fix (`fix`)
- [ ] New feature (`feat`)
- [ ] Documentation (`docs`)
- [ ] Refactor or tests (`refactor` / `test`)
- [ ] CI or repository maintenance (`ci` / `chore`)

## Verification Checklist

- [ ] `go.mod` remains zero-dependency (Go standard library only, no `go.sum`)
- [ ] `gofmt -l .` produces no output
- [ ] `go vet ./...` passes
- [ ] `go test -race -count=1 ./...` passes
- [ ] Documentation and `CHANGELOG.md` (`Unreleased`) updated where relevant
- [ ] No live tokens, webhook URLs, or private workspace IDs included
