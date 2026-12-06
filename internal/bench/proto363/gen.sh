#!/bin/sh
# Generates the parsers that the measurement commands of the match-publication prototype import: the
# grammars of testdata/grammars with the options of generate.txt, and xml again with text-captures off
# (xmlnotc). Run from the repository root; the parsers are not committed.
#
#   internal/bench/proto363/gen.sh
#   (cd internal/bench/proto363/measure && go run . xml xmlnotc json csv cel cue duckdb golang python typescript yaml)
#   (cd internal/bench/proto363/measure && SCALE=1 SEP='
#   ' go run . python typescript duckdb cue yaml)
#   (cd internal/bench/proto363/alloc && go run . json csv xml python typescript duckdb cue yaml)
#   (cd internal/bench/proto363/alloc && MEM=1 go run . json csv xml yaml)
#   (cd internal/bench/proto363/alloc && DUMP=1 go run . json csv xml python typescript duckdb cue yaml)
#   (cd internal/bench/proto363/alloc && UNITS=1 go run . json csv xml yaml)
set -eu
out=internal/bench/proto363/parsers
mod=syntaxir.dev/sxir/$out
go build -o "$out/sxir.bin" ./cmd/sxir
grep -v '^#' testdata/grammars/generate.txt | while read -r name opts; do
	[ -n "$name" ] || continue
	# shellcheck disable=SC2086
	"$out/sxir.bin" gen -g "testdata/grammars/$name/$name.sxir" -module "$mod/$name" $opts -o "$out/$name" >/dev/null
done
"$out/sxir.bin" gen -g testdata/grammars/xml/xml.sxir -module "$mod/xmlnotc" -expectations -types -recognize -nodoc \
	-lib import -no-opt text-captures -o "$out/xmlnotc" >/dev/null
rm -f "$out/sxir.bin"
