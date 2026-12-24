#!/usr/bin/env bash
# Path classes shared by hack/gate-levels.sh (the levels a change needs, for hack/gate.sh auto and the landing train)
# and .agents/scripts/ready.sh (the golden record check).
# Sourced, never run. Each variable is an extended regular expression over module-relative paths, to match
# with grep -E.
#
#   GATE_DOCS_PATHS    documentation: changes here alone need the docs level
#   GATE_ENGINE_PATHS  the runtime and the backends: changes here need the engine level
#   GATE_GOLDEN_PATHS  the sources of golden files and the generators: changes here need the engine level, whose long
#                      tier pins the goldens, in the landing train (train.sh land checks it); the lane needs a code
#                      gate on the exact tip, which ready.sh checks (gates/tips/<tip>.ok, written by run-gate.sh)

GATE_DOCS_PATHS='^(docs/|spec/|site/|README\.md$)'
GATE_ENGINE_PATHS='^(internal/runtime/|pkg/runtime/|internal/backend/|internal/testing/codegentest/)'
GATE_GOLDEN_PATHS='^(testdata/grammars/|internal/runtime/(engine|state|document)/|internal/backend/codegen/|internal/analysis/lint/)'
