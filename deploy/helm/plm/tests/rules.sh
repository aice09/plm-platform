#!/usr/bin/env bash
# Rule checks for the chart (SEC-15, SEC-16). Each check renders the chart and asserts one rule, so a
# change that drops the rule fails here. Run from the repository root: deploy/helm/plm/tests/rules.sh
set -euo pipefail

chart="deploy/helm/plm"
failures=0

fail() { echo "FAIL: $1" >&2; failures=$((failures + 1)); }
pass() { echo "ok: $1"; }

render() { helm template plm "$chart" --namespace plm --kube-version 1.36.0 "$@"; }

# SEC-16: web.lan.allowFrom must list a peer when the LAN is enabled.
if render --set web.lan.enabled=true --set web.lan.tls.issuerRef.name=ca --set-json 'web.lan.allowFrom=[]' >/dev/null 2>&1; then
  fail "SEC-16 LAN enabled with an empty allowFrom rendered"
else
  pass "SEC-16 LAN enabled with an empty allowFrom is refused"
fi
if render -f "$chart/ci/lan-values.yaml" >/dev/null 2>&1; then
  pass "SEC-16 LAN enabled with allowFrom set renders"
else
  fail "SEC-16 the LAN CI values no longer render"
fi

# SEC-44: web.lan.externalTrafficPolicy is rendered when set, absent by default, and limited to Cluster or Local.
lansvc() { render --show-only templates/web-lan.yaml -f "$chart/ci/lan-values.yaml" "$@" 2>/dev/null || true; }
if grep -q 'externalTrafficPolicy: Local' <<<"$(lansvc --set web.lan.externalTrafficPolicy=Local)" \
  && ! grep -q 'externalTrafficPolicy' <<<"$(lansvc)"; then
  pass "SEC-44 externalTrafficPolicy renders only when set"
else
  fail "SEC-44 externalTrafficPolicy rendering"
fi
if render -f "$chart/ci/lan-values.yaml" --set web.lan.externalTrafficPolicy=Bogus >/dev/null 2>&1; then
  fail "SEC-44 an unknown externalTrafficPolicy rendered"
else
  pass "SEC-44 an unknown externalTrafficPolicy is refused"
fi

# SEC-16: the migration Job has its own NetworkPolicy: DNS and Postgres egress, no ingress.
migrate="$(render --show-only templates/networkpolicy-migrate.yaml -f "$chart/ci/lan-values.yaml" 2>/dev/null || true)"
if grep -q 'app.kubernetes.io/component: migrate' <<<"$migrate" && grep -q 'helm.sh/hook-weight: "-10"' <<<"$migrate" \
  && grep -q 'port: 53' <<<"$migrate" && ! grep -q 'from:' <<<"$migrate"; then
  pass "SEC-16 migration Job NetworkPolicy renders as a hook with DNS egress and no ingress"
else
  fail "SEC-16 migration Job NetworkPolicy is missing or has ingress rules"
fi
if grep -q 'port: 5432' <<<"$(render --show-only templates/networkpolicy-migrate.yaml \
  --set-json 'networkPolicy.egress.postgres.to=[{"ipBlock":{"cidr":"10.0.0.5/32"}}]' 2>/dev/null)"; then
  pass "SEC-16 migration Job NetworkPolicy allows Postgres when a destination is set"
else
  fail "SEC-16 migration Job NetworkPolicy does not allow Postgres"
fi

# SEC-15: nginx limits sign-in pages and POST requests, and answers 429.
lan="$(render --show-only templates/web-lan.yaml -f "$chart/ci/lan-values.yaml")"
for want in 'limit_req_status 429' 'zone=plm_signin' 'location ~ ^/(signin|api/auth/signin|api/auth/callback)'; do
  if grep -qF "$want" <<<"$lan"; then pass "SEC-15 nginx: $want"; else fail "SEC-15 nginx is missing: $want"; fi
done
# Every POST is limited: the general location must carry the write zone itself.
if grep -A1 -F 'location / {' <<<"$lan" | grep -qF 'zone=plm_write'; then
  pass "SEC-15 nginx: POST limit on location /"
else
  fail "SEC-15 nginx: location / has no POST limit"
fi

# SEC-15: the API reads its rate limit from the environment.
cm="$(render --show-only templates/configmap.yaml)"
for want in 'PLM_RATE_LIMIT_PER_SECOND: "10"' 'PLM_RATE_LIMIT_BURST: "60"'; do
  if grep -qF "$want" <<<"$cm"; then pass "SEC-15 API: $want"; else fail "SEC-15 API config is missing: $want"; fi
done

if [ "$failures" -gt 0 ]; then
  echo "$failures rule check(s) failed" >&2
  exit 1
fi
echo "all chart rule checks passed"
