#!/usr/bin/env bash
# Day 70 audit: nine security checks from Day 63 plus the coherence greps.
# Static checks only; does not need the server to be running.
set -uo pipefail

cd "$(dirname "$0")/.."
fail=0
pass() { echo "PASS  $1"; }
bad()  { echo "FAIL  $1"; fail=1; }

check() { # check "name" command...
  local name="$1"; shift
  if "$@" >/dev/null 2>&1; then pass "$name"; else bad "$name"; fi
}

echo "== Security posture (9 checks) =="

# 1. No committed production secret / insecure JWT default.
if grep -rn "supersecretjwtsecret\|JWT_SECRET=.*[A-Za-z0-9]" cmd internal .env.example 2>/dev/null | grep -v "required" | grep -q .; then
  bad "1. no hardcoded JWT secret or default"
else
  pass "1. no hardcoded JWT secret or default"
fi

# 2. Required config is enforced at startup.
check "2. JWT_SECRET required at loadConfig" \
  grep -q 'JWT_SECRET is required' cmd/api/config.go

# 3. Security headers middleware sets nosniff, frame deny, referrer policy.
if grep -q 'X-Content-Type-Options' cmd/api/middleware.go &&
   grep -q 'X-Frame-Options' cmd/api/middleware.go &&
   grep -q 'Referrer-Policy' cmd/api/middleware.go; then
  pass "3. security headers present"
else
  bad "3. security headers present"
fi

# 4. CORS uses an explicit allow-list, never a wildcard.
if grep -rn 'Access-Control-Allow-Origin' cmd/api | grep -q '\*'; then
  bad "4. CORS has no wildcard origin"
else
  pass "4. CORS has no wildcard origin"
fi

# 5. Global rate limiter is in the middleware chain.
check "5. global rate limiter wired in routes" \
  grep -q 'app.rateLimit' cmd/api/routes.go

# 6. Protected routes use requireAuth/role wrappers.
protected='POST /v1/orders|GET /v1/orders"|GET /v1/orders/\{id\}"|PATCH /v1/orders/\{id\}|POST /v1/dishes/\{id\}/image|POST /v1/stream/ticket'
if grep -E "mux.Handle\(\"($protected)" cmd/api/routes.go | grep -vqE 'authed\(|role\('; then
  bad "6. protected routes wrapped with auth/role"
else
  pass "6. protected routes wrapped with auth/role"
fi

# 7. Role checks fail closed.
if grep -q 'slices.Contains(roles' cmd/api/middleware.go && grep -q 'app.forbidden' cmd/api/middleware.go; then
  pass "7. requireRole fails closed"
else
  bad "7. requireRole fails closed"
fi

# 8. Path IDs and storage keys are validated against traversal.
if grep -q 'readID' cmd/api/helpers.go && grep -q 'ErrUnsafePath' internal/storage/storage.go; then
  pass "8. id validation and storage traversal guard"
else
  bad "8. id validation and storage traversal guard"
fi

# 9. Uploads sniff content, allow-list MIME types, forbid SVG, use config limit.
if grep -q 'DetectContentType' internal/upload/upload.go &&
   grep -q 'AllowedTypes' internal/upload/upload.go &&
   ! grep -q 'image/svg' internal/upload/upload.go &&
   grep -q 'maxUploadBytes' cmd/api/uploads.go; then
  pass "9. upload sniffing, allow-list, no SVG, configurable limit"
else
  bad "9. upload sniffing, allow-list, no SVG, configurable limit"
fi

echo
echo "== Coherence greps =="
echo "-- PathValue count vs app.can count --"
pv=$(grep -rn "PathValue" cmd/api --include='*.go' | grep -v _test | wc -l | tr -d ' ')
can=$(grep -rn "app\.can" cmd/api --include='*.go' | grep -v _test | wc -l | tr -d ' ')
echo "PathValue=$pv app.can=$can (readID centralises PathValue; each ownership site calls app.can*)"
if [ "$pv" -lt 1 ] || [ "$can" -lt 1 ]; then bad "PathValue/app.can present"; else pass "PathValue/app.can present"; fi

echo "-- error responses outside errors.go --"
stray=$(grep -rnE 'writeJSON\(w, http\.Status(BadRequest|Unauthorized|Forbidden|NotFound|UnprocessableEntity|TooManyRequests|InternalServerError)' cmd/api --include='*.go' | grep -v _test | grep -v 'cmd/api/errors.go' || true)
if [ -n "$stray" ]; then echo "$stray"; bad "no error status written outside errors.go"; else pass "no error status written outside errors.go"; fi

echo "-- log attribute names --"
grep -rho '"[a-z_]*",' cmd/api internal --include='*.go' | grep -v _test | sort | uniq -c | sort -rn | head -20
if grep -rnE '"(userId|userid|orderId|requestId)"' cmd/api internal --include='*.go' | grep -v _test | grep -q .; then
  bad "log attribute vocabulary is snake_case"; else pass "log attribute vocabulary is snake_case"; fi

echo "-- hard-coded hosts/ports/urls (excluding tests and config defaults) --"
hard=$(grep -rnE 'localhost|8080|http://' cmd internal --include='*.go' | grep -v _test | grep -v 'cmd/api/config.go' | grep -v '^Binary' || true)
if [ -n "$hard" ]; then
  echo "$hard"
  if echo "$hard" | grep -vE '^cmd/api/routes.go:.*@host|^internal/.*example' | grep -q .; then
    bad "no stray hard-coded URLs outside config"; else pass "only documentation annotations contain example URLs"; fi
else
  pass "no stray hard-coded URLs outside config"
fi

echo
if [ "$fail" -eq 0 ]; then
  echo "audit: all checks passed"
else
  echo "audit: FAILED"
  exit 1
fi
