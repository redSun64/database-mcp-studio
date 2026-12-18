#!/usr/bin/env sh
set -eu
ROOT="$(cd "$(dirname "$0")" && pwd)"
OUT="${1:-$ROOT/build}"
mkdir -p "$OUT/classes"
find "$ROOT/src/main/java" -name '*.java' > "$OUT/sources.list"
javac -encoding UTF-8 -d "$OUT/classes" @"$OUT/sources.list"
jar --create --file "$OUT/jdbc-bridge.jar" --main-class studio.jdbc.JdbcBridge -C "$OUT/classes" .
echo "Built $OUT/jdbc-bridge.jar"
