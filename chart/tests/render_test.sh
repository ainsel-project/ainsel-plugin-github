#!/usr/bin/env bash
# Render tests for the github Helm chart.
#
# The chart has one rule that a plain `helm lint` cannot check: it must refuse
# to render at all without image.digest, because AInsel's Plugin resource pins
# the image by digest and a rendering with an empty digest would install a
# plugin that resolves to no image (or to a mutable tag). These tests pin that,
# the objects the chart is made of, the names that have to agree across them,
# the labels and peers AInsel's own platform NetworkPolicy needs to reach a
# plugin pod, the rule that .Values.service.port is the only place a port
# comes from, the github-specific additions: the enterprise target that must
# name its host, and the store PVC that $DATA_DIR points at. It also pins the
# optional caller-key mount and what the chart does not carry: no chart-created
# Secret, no RBAC for one, and no egress beyond the hub and DNS.
#
# Usage: bash chart/tests/render_test.sh
set -euo pipefail

CHART_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# A real-length digest: AInsel verifies it against the registry, a short stub
# like sha256:abc would let a truncated digest slip through.
DIGEST="sha256:7f3c1a9e4b2d856f0a1c3e5d7b9f13579ace02468bdf13579ace02468bdf1357"
REPOSITORY="ghcr.io/ainsel-project/ainsel-plugin-github"

if ! command -v helm >/dev/null 2>&1; then
  echo "FAIL helm is required to render the chart" >&2
  exit 1
fi

pass() { printf 'PASS %s\n' "$1"; }
fail() {
  printf 'FAIL %s\n' "$1" >&2
  exit 1
}

# render renders the chart with the digest set; extra arguments (values flags,
# --set/--show-only) are passed through.
render() {
  helm template t "$CHART_DIR" --set "image.digest=${DIGEST}" "$@"
}

# --- (a) no digest: the render must fail loudly ------------------------------

if out="$(helm template t "$CHART_DIR" 2>&1)"; then
  fail "helm template without image.digest succeeded, expected it to fail"
fi
case "$out" in
*"image.digest is required"*) pass "render without image.digest fails with 'image.digest is required'" ;;
*) fail "helm template without image.digest failed for another reason: $out" ;;
esac

# --- (b) with a digest: every object renders as AInsel expects ---------------

out="$(render)"

for want in \
  'kind: Deployment' \
  'kind: Service' \
  'kind: NetworkPolicy' \
  'kind: Plugin' \
  'apiVersion: ainsel.dev/v1alpha1' \
  'name: github' \
  "digest: ${DIGEST}" \
  'ainsel.dev/plugin: github' \
  'path: /healthz' \
  'runAsNonRoot: true' \
  'runAsUser: 65532' \
  'runAsGroup: 65532' \
  'readOnlyRootFilesystem: true' \
  'allowPrivilegeEscalation: false' \
  'seccompProfile:' \
  'type: RuntimeDefault' \
  '- ALL' \
  'name: http' \
  'containerPort: 8080' \
  'value: "8080"' \
  'name: plugin-key' \
  'secretName: ainsel-plugin-github-key' \
  'mountPath: /etc/ainsel/plugin-key' \
  'readOnly: true' \
  'optional: true'; do
  grep -qF -- "$want" <<<"$out" || fail "render output is missing '${want}'"
  pass "render output contains '${want}'"
done

# The image is pinned by digest, never by a mutable tag.
grep -Eq -- "^[[:space:]]*image: \"?${REPOSITORY}@${DIGEST}\"?$" <<<"$out" ||
  fail "render output does not pin the image to ${REPOSITORY}@${DIGEST}"
pass "render output pins the image to '${REPOSITORY}@${DIGEST}'"

# --- pod template labels -----------------------------------------------------
#
# AInsel's platform NetworkPolicy selects plugin pods by ainsel.io/plugin: "true"
# and admits the hub and the event-gateway operator to them; a pod without the
# label is selected by nothing and gets no traffic at all. It belongs on the pod
# template only: spec.selector.matchLabels is immutable once set, so a label that
# is not part of the identity of the Deployment must never enter it.

deployment="$(render --show-only templates/deployment.yaml || true)"
pod_labels="$(awk '
  /^  template:/ { tpl = 1 }
  tpl && /^    metadata:/ { meta = 1; next }
  meta && /^    spec:/ { exit }
  meta { print }
' <<<"$deployment")"
grep -qE -- 'ainsel\.io/plugin:[[:space:]]*"true"' <<<"$pod_labels" ||
  fail "pod template is not labelled ainsel.io/plugin: \"true\": $pod_labels"
pass "pod template carries the ainsel.io/plugin \"true\" label"

selector_labels="$(awk '
  /^  selector:/ { sel = 1; next }
  sel && /^  template:/ { exit }
  sel { print }
' <<<"$deployment")"
if grep -qF 'ainsel.io/plugin' <<<"$selector_labels"; then
  fail "deployment selector contains ainsel.io/plugin, selectors must stay immutable: $selector_labels"
fi
pass "deployment selector keeps ainsel.io/plugin out (it is not a selector label)"

# The plugin calls the hub with the credential the hub forwarded; the hub's
# address is a value, never a literal in the binary. An empty hub.url leaves the
# env empty, which the binary reads as "hub calls disabled".
grep -qE -- '^[[:space:]]*- name: HUB_URL$' <<<"$deployment" ||
  fail "container has no HUB_URL env: $deployment"
pass "container gets a HUB_URL env"
grep -qF 'value: "http://hub:8080"' <<<"$deployment" ||
  fail "HUB_URL does not default to the hub Service in AInsel's namespace: $deployment"
pass "HUB_URL defaults to http://hub:8080"
# hub.port must agree with the port in hub.url (the egress rule cross-checks
# them), so an override sets the pair.
grep -qF 'value: "http://hub.example.test:9091"' <(render --set 'hub.url=http://hub.example.test:9091' --set hub.port=9091 --show-only templates/deployment.yaml) ||
  fail "hub.url does not override HUB_URL"
pass "hub.url overrides HUB_URL"

# The Plugin CR is what AInsel proxies to, so its spec.service.name must be the
# name the Service actually gets -- a rename in either template breaks routing.
# `|| true` keeps a broken template in the failure message rather than exiting
# silently on the first bad render.
service_render="$(render --show-only templates/service.yaml || true)"
service_name="$(awk '/^metadata:/{meta=1; next} meta && /^  name: /{print $2; exit}' <<<"$service_render")"
[ -n "$service_name" ] || fail "could not read the Service name from the render"
service_port="$(awk '/^  ports:/{ports=1; next} ports && /^ +port: /{print $2; exit}' <<<"$service_render")"
[ -n "$service_port" ] || fail "could not read the Service port from the render"

plugin="$(render --show-only templates/plugin.yaml || true)"
plugin_service_name="$(awk '/^  service:/{svc=1; next} svc && /^    name: /{print $2; exit}' <<<"$plugin")"
[ "$plugin_service_name" = "$service_name" ] ||
  fail "Plugin CR references service name '${plugin_service_name}', the Service is named '${service_name}'"
pass "Plugin CR references the rendered Service name '${service_name}'"

plugin_service_port="$(awk '/^  service:/{svc=1; next} svc && /^    port: /{print $2; exit}' <<<"$plugin")"
[ "$plugin_service_port" = "$service_port" ] ||
  fail "Plugin CR references service port '${plugin_service_port}', the Service listens on '${service_port}'"
pass "Plugin CR references the rendered Service port '${service_port}'"

# approvedPermissions is now the plugin's default read set: the render carries
# the three the hub's route gate maps for it. Switching the list off must still
# leave it off the resource rather than rendering an empty one.
for want in 'invocations:read' 'observability:read' 'agents:read'; do
  grep -qF -- "- ${want}" <<<"$plugin" ||
    fail "Plugin CR does not default approvedPermissions to include '${want}': $plugin"
done
pass "Plugin CR defaults approvedPermissions to the three read permissions"

if grep -q 'approvedPermissions' <(render --set 'plugin.approvedPermissions=null'); then
  fail "Plugin CR renders approvedPermissions when the list is null"
fi
pass "Plugin CR omits approvedPermissions when switched off"

grep -qF 'approvedPermissions:' <(render --set 'plugin.approvedPermissions={invocations:read}') ||
  fail "Plugin CR drops approvedPermissions when one is set"
pass "Plugin CR renders approvedPermissions when set"

# groupAccess is optional the same way: it names the groups whose background
# identity the plugin may act for, and an empty list is not a grant of nothing.
if grep -q 'groupAccess' <<<"$plugin"; then
  fail "Plugin CR renders groupAccess when the list is empty"
fi
pass "Plugin CR omits empty groupAccess"

grep -qF 'groupAccess:' <(render --set 'plugin.groupAccess={sre}') ||
  fail "Plugin CR drops groupAccess when one is set"
pass "Plugin CR renders groupAccess when set"

# Optional objects stay optional: switching them off removes them entirely.
if grep -q 'kind: Plugin' <(render --set plugin.create=false); then
  fail "plugin.create=false still renders the Plugin resource"
fi
pass "plugin.create=false omits the Plugin resource"

if grep -q 'kind: NetworkPolicy' <(render --set networkPolicy.enabled=false); then
  fail "networkPolicy.enabled=false still renders the NetworkPolicy"
fi
pass "networkPolicy.enabled=false omits the NetworkPolicy"

# The NetworkPolicy must admit exactly the two platform clients that reach a
# plugin pod -- the hub proxy and the event-source-gateway operator -- each as
# its own podSelector peer, and nothing else, on the service port. A single
# merged peer would AND the two label sets and admit neither. The count is
# scoped to the ingress section: the egress section carries its own podSelector
# for the hub (pinned in (c7)).
np="$(render --show-only templates/networkpolicy.yaml || true)"
for peer in 'app.kubernetes.io/component: hub' 'app.kubernetes.io/component: event-gateway-operator'; do
  grep -qF -- "$peer" <<<"$np" ||
    fail "NetworkPolicy does not allow the '${peer}' pod selector"
  pass "NetworkPolicy allows ingress from '${peer}'"
done
# The core renamed these components (hub-backend -> hub, k8s-event-source-gateway-operator
# -> event-gateway-operator). The two greps above are substring matches, so a
# stale name would still satisfy them -- pin the old names out.
if grep -qE 'component: (hub-backend|k8s-event-source-gateway-operator)' <<<"$np"; then
  fail "NetworkPolicy still names a pre-rename component label: $np"
fi
pass "NetworkPolicy names no pre-rename hub/operator component label"

ingress_section="$(awk '/^[[:space:]]*ingress:/{i=1} i && /^[[:space:]]*egress:/{exit} i {print}' <<<"$np")"
peers="$(grep -c -- '- podSelector:' <<<"$ingress_section" || true)"
[ "$peers" = "2" ] ||
  fail "NetworkPolicy ingress renders ${peers} podSelector peers, expected the hub and the operator as two of them"
pass "NetworkPolicy renders the two ingress peers as separate podSelector entries"
grep -qE -- "port: ${service_port}" <<<"$np" ||
  fail "NetworkPolicy does not restrict ingress to the service port"
pass "NetworkPolicy restricts ingress to the service port ${service_port}"

# --- (c) service.port is the only place the port comes from ------------------
#
# The container port, the $PORT the binary reads, the Service and the
# NetworkPolicy must all follow .Values.service.port. A chart that hardcoded the
# container port while the Service and the NetworkPolicy moved would send DNAT'd
# traffic to a port nothing listens on: the plugin would serve nothing while
# every object rendered happily. That makes it a test, not a comment.

moved="$(render --set service.port=9090 --show-only templates/deployment.yaml || true)"
grep -qF 'containerPort: 9090' <<<"$moved" ||
  fail "service.port=9090 does not move containerPort: $moved"
pass "service.port=9090 moves containerPort to 9090"
grep -qF 'value: "9090"' <<<"$moved" ||
  fail "service.port=9090 does not move the PORT env: $moved"
pass "service.port=9090 moves the PORT env to \"9090\""
# Checked per form rather than as a bare '8080': the HUB_URL default legitimately
# carries the hub's own port, which is the hub's Service port and not this
# container's. What must never appear is a copy of service.port, in any of the
# three shapes the container can take it.
for hard in 'containerPort: 8080' 'port: 8080' 'value: "8080"'; do
  if grep -qF -- "$hard" <<<"$moved"; then
    fail "service.port=9090 still leaves a hardcoded '${hard}' in the Deployment: $moved"
  fi
done
pass "service.port=9090 leaves no hardcoded 8080 in the Deployment"

svc_moved="$(render --set service.port=9090 --show-only templates/service.yaml || true)"
grep -qE -- '^[[:space:]]+port: 9090$' <<<"$svc_moved" ||
  fail "service.port=9090 does not move the Service port: $svc_moved"
pass "service.port=9090 moves the Service port to 9090"

np_moved="$(render --set service.port=9090 --show-only templates/networkpolicy.yaml || true)"
grep -qE -- '^[[:space:]]+port: 9090$' <<<"$np_moved" ||
  fail "service.port=9090 does not move the NetworkPolicy port: $np_moved"
pass "service.port=9090 moves the NetworkPolicy port to 9090"

# --- (c2) an empty allowFrom would be allow-all: the render must refuse it ---

for bad in 'networkPolicy.allowFrom=null' 'networkPolicy.allowFrom[0]=null'; do
  if out="$(render --set "$bad" 2>&1)"; then
    fail "render with $bad succeeded, expected it to fail"
  fi
  case "$out" in
  *"networkPolicy.allowFrom"*) pass "render with $bad fails instead of allowing every source" ;;
  *) fail "render with $bad failed for another reason: $out" ;;
  esac
done

# --- (c3) the store: a PVC, and DATA_DIR pointing at its mount -------

# The store (event subjects and observed groups) outlives a pod only if there is
# a volume for it, and the volume only works if $DATA_DIR and the mountPath are
# the same directory read twice. Both halves are pinned, and so is the fsGroup
# that makes the mount writable for the nonroot uid at all.
grep -qE -- '^[[:space:]]*- name: DATA_DIR$' <<<"$deployment" ||
  fail "container has no DATA_DIR env: $deployment"
pass "container gets a DATA_DIR env"
grep -qF 'value: /data' <<<"$deployment" ||
  fail "DATA_DIR does not point at /data: $deployment"
pass "DATA_DIR points at /data"
mount_path="$(awk '/volumeMounts:/{vm=1; next} vm && /mountPath:/{print $2; exit}' <<<"$deployment")"
[ "$mount_path" = "/data" ] ||
  fail "the data volume is mounted at '${mount_path}', where DATA_DIR says /data"
pass "the data volume is mounted where DATA_DIR points"
grep -qF 'fsGroup: 65532' <<<"$deployment" ||
  fail "the pod has no fsGroup; the first write to the volume would be a permission error: $deployment"
pass "the pod sets fsGroup 65532 so the volume is writable"

pvc="$(render --show-only templates/pvc.yaml || true)"
grep -qF 'kind: PersistentVolumeClaim' <<<"$pvc" ||
  fail "the chart renders no PersistentVolumeClaim for the store: $pvc"
pass "the chart renders a PersistentVolumeClaim for the store"
grep -qF 'name: t-github-data' <<<"$pvc" ||
  fail "the PVC is not named t-github-data: $pvc"
pass "the PVC carries the release-scoped name"
grep -qF 'storageClassName: "fast-ssd"' <(render --set 'persistence.storageClass=fast-ssd' --show-only templates/pvc.yaml) ||
  fail "persistence.storageClass does not reach the claim"
pass "persistence.storageClass reaches the claim"

# With persistence switched off the claim goes away, and the mount stays: the
# binary always has its $DATA_DIR, it just may not survive a restart.
no_pvc="$(render --set persistence.enabled=false)"
if grep -q 'kind: PersistentVolumeClaim' <<<"$no_pvc"; then
  fail "persistence.enabled=false still renders the PersistentVolumeClaim"
fi
grep -qF 'emptyDir: {}' <<<"$(render --set persistence.enabled=false --show-only templates/deployment.yaml)" ||
  fail "persistence.enabled=false drops the data mount instead of backing it with an emptyDir"
pass "persistence.enabled=false drops the claim and keeps the mount"

# --- (c4) no chart-created Secret, no secrets RBAC, and no identity that could write one ----

# Earlier negative-render cases reuse `out`; capture the complete chart again so
# these assertions inspect the rendered objects rather than an error message.
out="$(render)"

# The chart references the operator-provisioned caller-key Secret but does not
# create or replace its key material. A chart-created Secret would be a way for
# a compromised plugin pod to read or write namespace data it does not need.

if grep -q 'kind: Secret' <<<"$out"; then
  fail "the render carries a chart-created Secret; the operator provisions the key: $out"
fi
pass "the render carries no chart-created Secret"

# The key mount is optional and read-only in both persistence modes. It is a
# reference to a Secret the hub/operator provisions, not a second source of
# credentials for the plugin.
for want in \
  'name: plugin-key' \
  'secretName: ainsel-plugin-github-key' \
  'mountPath: /etc/ainsel/plugin-key' \
  'readOnly: true' \
  'optional: true'; do
  grep -qF -- "$want" <<<"$out" || fail "caller-key render output is missing '${want}'"
  pass "caller-key render output contains '${want}'"
done
no_pvc_deploy="$(render --set persistence.enabled=false --show-only templates/deployment.yaml)"
for want in 'name: plugin-key' 'mountPath: /etc/ainsel/plugin-key' 'readOnly: true' 'optional: true'; do
  grep -qF -- "$want" <<<"$no_pvc_deploy" || fail "persistence-disabled caller-key render is missing '${want}'"
done
pass "caller-key mount remains with persistence disabled"

if grep -qE 'kind: (Role|RoleBinding|ServiceAccount)' <<<"$out"; then
  fail "the render carries Role/RoleBinding/ServiceAccount RBAC; the plugin makes no cluster call: $out"
fi
pass "the render carries no RBAC"

deploy="$(render --show-only templates/deployment.yaml)"
if ! grep -qE '^ +serviceAccountName: default$' <<<"$deploy"; then
  fail "the Deployment must name the default ServiceAccount explicitly (an upgrade from 0.2.x otherwise keeps the deleted \"github\" account through the deprecated serviceAccount alias): $deploy"
fi
if ! grep -qE '^ +automountServiceAccountToken: false$' <<<"$deploy"; then
  fail "the pod mounts a ServiceAccount token, but the plugin makes no cluster call: $deploy"
fi
pass "the Deployment runs under the default ServiceAccount, without a token"
for gone in 'APP_SECRET_NAME' 'POD_NAMESPACE'; do
  if grep -qF "name: ${gone}" <<<"$deploy"; then
    fail "container still carries the ${gone} env: $deploy"
  fi
done
pass "no APP_SECRET_NAME or POD_NAMESPACE env"

# --- (c6) the GitHub target: kind and host, and enterprise without a host ----

grep -qE -- '^[[:space:]]*- name: GITHUB_TARGET_KIND$' <<<"$deployment" ||
  fail "container has no GITHUB_TARGET_KIND env: $deployment"
grep -qF 'value: "cloud"' <<<"$deployment" ||
  fail "GITHUB_TARGET_KIND does not default to cloud: $deployment"
pass "GITHUB_TARGET_KIND defaults to cloud"
grep -qE -- '^[[:space:]]*- name: GITHUB_HOST$' <<<"$deployment" ||
  fail "container has no GITHUB_HOST env: $deployment"
pass "container gets a GITHUB_HOST env"
grep -qF 'value: "github.example.com"' <(render --set 'target.kind=enterprise' --set 'target.host=github.example.com' --show-only templates/deployment.yaml) ||
  fail "target.host does not reach GITHUB_HOST"
pass "target.host reaches GITHUB_HOST for an enterprise install"

# Enterprise without a host is an install that could serve nothing: every call
# and link would point at nowhere, so the render refuses rather than shipping it.
if out="$(render --set target.kind=enterprise 2>&1)"; then
  fail "render with target.kind=enterprise and no host succeeded, expected it to fail"
fi
case "$out" in
*"target.host is required"*) pass "render refuses enterprise without a host" ;;
*) fail "render with enterprise and no host failed for another reason: $out" ;;
esac

# A kind neither side knows is a typo that says nothing: the plugin reads an unknown
# kind as cloud, so github.com is where "enterprize" would end up talking. The render
# is the last place that still knows what was intended.
if out="$(render --set target.kind=enterprize --set target.host=github.example.com 2>&1)"; then
  fail "render with target.kind=enterprize succeeded, expected it to fail"
fi
case "$out" in
*"target.kind must be"*) pass "render refuses a target.kind neither side knows" ;;
*) fail "render with an unknown target.kind failed for another reason: $out" ;;
esac

# --- (c7) the plugin's egress rules: the hub, and nothing else ---------------

grep -qF -- '- Egress' <<<"$np" ||
  fail "NetworkPolicy has no Egress policy type although networkPolicy.egress defaults to true: $np"
pass "NetworkPolicy includes Egress by default"

# The plugin calls nothing of its own: no GitHub API, no Kubernetes API. A
# 443 or 6443 egress rule would be the old credential-writing plugin's, and on
# a policy-enforcing cluster it is a door a compromised pod could not have
# opened before.
if grep -qE -- '^[[:space:]]+port: 443$' <<<"$np"; then
  fail "NetworkPolicy still allows egress to 443: $np"
fi
if grep -qE -- '^[[:space:]]+port: 6443$' <<<"$np"; then
  fail "NetworkPolicy still allows egress to the Kubernetes API: $np"
fi
pass "NetworkPolicy allows no egress to 443 or the Kubernetes API"

# The Egress type denies every destination the policy does not name -- the hub
# among them -- so a policy that names only GitHub cuts the plugin off from the
# hub it cannot work without (invocations, cost, everything behind HUB_URL).
# Whenever Egress is present, the hub must be one of its named destinations.
egress_section="$(awk '/^[[:space:]]*egress:/{e=1} e {print}' <<<"$np")"
grep -qF -- '- to:' <<<"$egress_section" ||
  fail "egress names no destination; the hub calls the plugin makes would be denied: $egress_section"
pass "egress names the hub as a destination"
grep -qF 'app.kubernetes.io/component: hub' <<<"$egress_section" ||
  fail "egress does not name the hub pods (networkPolicy.hubSelector): $egress_section"
pass "egress targets the hub pods"
grep -qE -- '^[[:space:]]+port: 8080$' <<<"$egress_section" ||
  fail "egress does not open the hub port: $egress_section"
pass "egress opens the hub port"
# DNS on both transports: even the hub's in-cluster name has to resolve,
# resolvers fall back to TCP on truncated answers, and a pod that cannot resolve
# anything is the bug report that follows.
grep -qE -- '^[[:space:]]+- protocol: UDP$' <<<"$egress_section" ||
  fail "egress has no UDP DNS rule: $egress_section"
awk '/protocol: TCP/{getline; if ($0 ~ /port: 53$/) found=1} END{exit !found}' <<<"$egress_section" ||
  fail "egress has no TCP DNS rule: $egress_section"
pass "egress allows DNS over UDP and TCP"

# hub.port is the egress rule's port, and it must agree with hub.url: a rule
# for a port HUB_URL never calls is the same trap in the other direction, so
# the render refuses a mismatch and moves with the pair when both are set.
if out="$(render --set 'hub.url=http://hub.example.test:9091' 2>&1)"; then
  fail "render with hub.url on :9091 and the default hub.port=8080 succeeded, expected it to fail"
fi
case "$out" in
*"hub.port"*) pass "render refuses a hub.port that disagrees with hub.url" ;;
*) fail "render with a mismatched hub.port failed for another reason: $out" ;;
esac
hub_moved="$(render --set 'hub.url=http://hub.example.test:9091' --set hub.port=9091 --show-only templates/networkpolicy.yaml || true)"
grep -qE -- '^[[:space:]]+port: 9091$' <<<"$hub_moved" ||
  fail "hub.port=9091 does not move the hub egress port: $hub_moved"
pass "hub.port=9091 moves the hub egress port"

# An empty hub.url disables hub calls in the binary but does not lift the
# policy: the Egress type is still there, so the hub rule must still render.
no_url_np="$(render --set 'hub.url=' --show-only templates/networkpolicy.yaml || true)"
grep -qF -- '- to:' <<<"$no_url_np" ||
  fail "with an empty hub.url the Egress type stays but the hub rule disappears: $no_url_np"
pass "the hub egress rule renders even with an empty hub.url"

np_off="$(render --set networkPolicy.egress=false --show-only templates/networkpolicy.yaml || true)"
if grep -qF -- '- Egress' <<<"$np_off"; then
  fail "networkPolicy.egress=false still renders an Egress policy type: $np_off"
fi
if grep -qF -- '- to:' <<<"$np_off"; then
  fail "networkPolicy.egress=false still renders an egress rule: $np_off"
fi
pass "networkPolicy.egress=false leaves an ingress-only policy"

# --- (c8) imagePullSecrets: none by default, rendered onto the pod when set ---
# Pull secrets for a private registry are named on the pod, so they travel with
# the chart.

if grep -qF -- 'imagePullSecrets:' <<<"$deploy"; then
  fail "default render carries imagePullSecrets, expected none: $deploy"
fi
pass "default render carries no imagePullSecrets"

deploy_ps="$(render --show-only templates/deployment.yaml --set 'imagePullSecrets[0].name=regcred')"
grep -A1 -- 'imagePullSecrets:' <<<"$deploy_ps" | grep -Eq -- '^[[:space:]]+- name: regcred$' ||
  fail "imagePullSecrets[0].name=regcred does not render onto the pod: $deploy_ps"
pass "imagePullSecrets[0].name=regcred renders onto the pod"

# --- (d) the chart lints -----------------------------------------------------

if ! lint_out="$(helm lint "$CHART_DIR" --set "image.digest=${DIGEST}" 2>&1)"; then
  fail "helm lint failed: ${lint_out}"
fi
pass "helm lint passes with image.digest set"

printf '\nAll chart render checks passed.\n'
