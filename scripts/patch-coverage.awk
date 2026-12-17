# SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
# SPDX-License-Identifier: AGPL-3.0-or-later

# Read a zero-context git diff followed by a Go coverage profile.
/^\+\+\+ b\// { file = substr($0, 7); next }
/^@@ / {
    n = split(substr($3, 2), range, ",")
    count = n == 1 ? 1 : range[2]
    for (i = 0; i < count; i++)
        changed[file, range[1] + i] = 1
    next
}
index($1, module "/") == 1 && $2 > 0 {
    path = substr($1, length(module) + 2)
    sub(/:.*/, "", path)
    split(substr($1, index($1, ":") + 1), pos, /[.,]/)
    # Go uses an exclusive end position. Count each changed line once.
    last = pos[3] - (pos[4] == 1)
    for (i = pos[1]; i <= last; i++) {
        if ((path, i) in changed)
            hits[path, i] += $3
    }
}
END {
    for (line in hits) {
        total++
        if (hits[line] > 0) covered++
    }
    if (!total) {
        print "No changed Go lines in the coverage profile."
        exit
    }
    printf "Local patch coverage: %.2f%% (%d/%d lines, target %d%%)\n", 100 * covered / total, covered, total, target
    if (100 * covered < target * total) exit 1
}
