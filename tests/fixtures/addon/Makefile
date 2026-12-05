ROCKSBIN := $(HOME)/.luarocks/bin

.PHONY: test-ci
test-ci:
	@rm -rf luacov-html luacov.*out && mkdir -p luacov-html && $(ROCKSBIN)/busted --coverage -o=TAP WBTReleaseProcessChecker_spec && $(ROCKSBIN)/luacov
