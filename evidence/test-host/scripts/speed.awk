function med(a, n,   i, j, t) { for (i = 1; i <= n; i++) for (j = i + 1; j <= n; j++) if (a[j] < a[i]) { t = a[i]; a[i] = a[j]; a[j] = t }; return (n % 2) ? a[(n + 1) / 2] : (a[n / 2] + a[n / 2 + 1]) / 2 }
/^NLC-START /  { cs[$2] = $3 }
/^NLC-LINE /   { if ($0 ~ /stale/ && !(($2) in cf)) cf[$2] = $3 - cs[$2]; if ($0 ~ /rounds, [0-9]+ violations/) { cv[$2] = $(NF - 1); cr[$2] = $(NF - 3) } }
/^NLGO-START / { gs[$2] = $3 }
/^NLGO-LINE /  { if ($0 ~ /violation at iteration/ && !(($2) in gf)) gf[$2] = $3 - gs[$2] }
/^NLGO-RUN /   { if (match($0, /"violations":[0-9]+/)) gv[$2] = substr($0, RSTART + 13, RLENGTH - 13); if (match($0, /"iterations":[0-9]+/)) gi[$2] = substr($0, RSTART + 13, RLENGTH - 13) }
END {
  printf "{\"kernel\":\"%s\",\"host\":\"%s\",\"unit\":\"seconds to first violation in a 60 s run; null when none\",", k, host
  for (tool = 0; tool < 2; tool++) {
    n = 0; none = 0
    for (i = 1; i <= 10; i++) { first = tool ? gf[i] : cf[i]; if (first == "") none++; else a[++n] = first }
    printf "\"%s\":{\"runs\":10,\"without_violation\":%d,", tool ? "go" : "c", none
    if (n) printf "\"median_first_violation_s\":%.2f,\"min\":%.2f,\"max\":%.2f,", med(a, n), a[1], a[n]
    printf "\"violations_per_run\":["
    for (i = 1; i <= 10; i++) { v = tool ? gv[i] : cv[i]; if (v == "") v = "null"; printf "%s%s", (i > 1) ? "," : "", v }
    printf "],\"first_violation_s\":["
    for (i = 1; i <= 10; i++) { v = tool ? gf[i] : cf[i]; if (v == "") v = "null"; printf "%s%s", (i > 1) ? "," : "", v }
    printf "],\"work_per_run\":["
    for (i = 1; i <= 10; i++) { v = tool ? gi[i] : cr[i]; if (v == "") v = "null"; printf "%s%s", (i > 1) ? "," : "", v }
    printf "]}%s", tool ? "" : ","
    delete a
  }
  print "}"
}
