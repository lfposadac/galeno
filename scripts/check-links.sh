#!/usr/bin/env bash
# Verifica que los enlaces relativos de los archivos Markdown apunten a archivos
# que existen. Los enlaces externos (http, https, mailto) y los anclas se ignoran.
set -euo pipefail
cd "$(dirname "$0")/.."

fail=0
while IFS= read -r file; do
  dir=$(dirname "$file")
  while IFS= read -r target; do
    path=${target%%#*}
    [ -z "$path" ] && continue
    if [ ! -e "$dir/$path" ]; then
      echo "::error file=$file::enlace roto: $target"
      fail=1
    fi
  done < <(grep -oE '\]\([^)]+\)' "$file" | sed -E 's/^\]\((.*)\)$/\1/' | grep -vE '^(https?:|mailto:|#)' || true)
done < <(git ls-files '*.md')

exit $fail
