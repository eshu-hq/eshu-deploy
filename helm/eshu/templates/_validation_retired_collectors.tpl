{{- define "eshu.validate.retiredCollectors" -}}
{{- $retiredKeys := list
  "awsCloudCollector"
  "cicdRunCollector"
  "confluenceCollector"
  "gcpCloudCollector"
  "grafanaCollector"
  "jiraCollector"
  "kubernetesLiveCollector"
  "ociRegistryCollector"
  "packageRegistryCollector"
  "pagerDutyCollector"
  "prometheusMimirCollector"
  "sbomAttestationCollector"
  "scannerWorker"
  "securityAlertCollector"
  "terraformStateCollector"
  "vaultLiveCollector"
-}}
{{- range $key := $retiredKeys -}}
{{- if hasKey $.Values $key -}}
{{- $entry := index $.Values $key -}}
{{- if and (not (kindIs "invalid" $entry)) (or (not (kindIs "map" $entry)) (get $entry "enabled")) -}}
{{- if eq $key "scannerWorker" -}}
{{- fail (printf "%s is retired: the in-tree monolith binary was removed from ghcr.io/eshu-hq/eshu. Migrate to digest-pinned satellite activations under componentExtensionCollector.activations (see helm/eshu/ci/scanner-activations.values.yaml and docs/kubernetes/run-an-extracted-collector.md)." $key) -}}
{{- else -}}
{{- fail (printf "%s is retired: the in-tree monolith binary was removed from ghcr.io/eshu-hq/eshu. Migrate to digest-pinned satellite activations under componentExtensionCollector.activations (see docs/kubernetes/run-an-extracted-collector.md)." $key) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
