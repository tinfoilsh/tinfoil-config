# tinfoil-config

Canonical Go types and validation for the measured Tinfoil workload config.

## Go API

```go
cfg, err := tinfoilconfig.Decode(data, tinfoilconfig.Options{})
```

The root package reads the measured JSON config and nothing else, so a program
that imports only it links no YAML parser. The `yamlconfig` package is for
programs that meet YAML: `yamlconfig.Decode` reads a config of any version,
and `yamlconfig.Normalize` returns the bytes to store and launch.

Use `HostDebugMode` for trusted debug-toolbox configuration. It permits the
reserved toolbox's runtime socket mounts; all other validation still applies.

## CLI

```sh
go run ./cmd/tinfoil-config config.yml
go run ./cmd/tinfoil-config --json config.yml > config.json
go run ./cmd/tinfoil-config --schema
```

The command exits non-zero and prints the schema or policy violation for
invalid input.

## JSON configs

A config that pins `cvm-version` `0.15.5-rc.1` or later (`JSONConfigMinVersion`)
is JSON. Its bytes are what is stored, measured and read, by the guest and by
verifiers, and YAML is refused there. Earlier versions keep YAML unchanged.

The bytes have exactly one form per config, so a config has exactly one digest:

- RFC 8785 canonical JSON: no whitespace, members sorted, minimal escaping.
- Numbers are integers between -(2^53-1) and 2^53-1. Fractional quantities
  (`containers[].cpus`, `shim.rate-limit`), durations and IDs
  (`provenance.github.repository_id`) are strings.
- No `null`: an absent member is left out.

`yamlconfig.Normalize` returns those bytes for any input: it translates YAML,
puts JSON in canonical form, and returns a config for an earlier version as it
is. `yamlconfig.ToJSON` is the translation alone. It is literal and goes one way: every member the YAML
states appears under the same name, nothing is added, and defaults stay with the
reader. Two things are made explicit because JSON has no equivalent:

- A network written with no settings (`app:`) becomes `{}`.
- A literal environment value becomes the text the container receives
  (`PORT: 8080` becomes `"8080"`). A value YAML would alter, such as an unquoted
  `1.10` (read as `1.1`), is refused until it is quoted.

Anchors, aliases and merge keys are not translated.

`tinfoil-config.schema.json` is the JSON Schema of the JSON form, generated from
the Go types (`JSONSchema`). YAML uses the same names and nesting.

## Model grants

`containers[].models` grants isolated named model mounts. Encrypted models
require an explicit grant; plaintext models without grants use shared mounts.

## Local attestation

`containers[].attestation: true` grants access to the local attestation socket.
Access defaults to false.

## Container provenance

`containers[].provenance` names the GitHub Actions workflow that must have built
the image. Verifiers reject a deployment whose attestation carries no matching
build attestation for the image digest. The section is optional.

```yaml
security:
  include-config-in-attestation: true
containers:
  - name: app
    image: ghcr.io/example/app@sha256:<digest>
    provenance:
      github:
        repository: example/app
        repository_id: 123456789
        workflow: release.yml
        ref: refs/tags/v1.2.3
        commit: 4f1c2d3e5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d
```

`repository_id` is the repository's numeric ID in plain decimal. `ref` is the
exact tag or branch ref the workflow ran for, such as `refs/heads/main`.
`commit` is the source commit it built, as 40 lowercase hexadecimal characters;
YAML takes it as the text written, quoted or not. All five members are required.
Verifiers read the requirement from the config, so declaring provenance requires
`security.include-config-in-attestation`.

## GPU security

`security.allow-unencrypted-nvlink` permits multi-GPU Hopper workloads (H100 and
H200), whose NVLink traffic is unencrypted. It defaults to false. The CVM enforces
this measured policy before enabling GPUs and starting workloads; opting in keeps
GPU, NVSwitch, and topology attestation checks enabled.

```yaml
gpus: 8
security:
  allow-unencrypted-nvlink: true
```

## CVM administration

`containers[].cvm_admin: true` grants administration of the entire CVM, including
other workloads and their secrets. The profile uses UID/GID 0, privileged
execution, and no-new-privileges disabled. The rootfs is writable unless
`read_only: true` is set. Admin access does not enable debug mode.

Admin containers use declared bridge `networks` and `ports`. Writable layers and
Docker state are ephemeral across CVM reboot; declared volumes provide persistent
storage.

## Nested containers

`containers[].nested: true` makes the container's root an administrator of the
container alone. The container runs in a user namespace of its own: its root
holds every capability over the container's namespaces, mounts, network stack
and cgroup, so it can create namespaces and child cgroups for the processes it
starts. To the rest of the CVM it is an ordinary user: it cannot change the
CVM's settings, raise its own resource limits, or reach other workloads and
their secrets.

The profile uses UID/GID 0 and does not combine with `cvm_admin`, `cap_add`,
`seal_register`, `persistent_volumes` or `runtime`. A nested container reaches
more of the kernel than an ordinary one, and it can take any address on the
networks it is attached to; the egress policy of those networks still applies.

## Direct SSH

Direct SSH requires `cvm-network.inbound-ports` to include 22 and one container
publishing guest port 22 on an attached network. For example, `ports: ["22:2223"]`
exposes a non-root SSH server listening on container port 2223. It does not grant
`cvm_admin` or change the container's user or privileges. The existing
`AdminSSH(cfg)` helper returns that mapping, or nil when none is enabled; its
name is retained for compatibility. Other published ports remain private, and
the debug toolbox suppresses the production SSH mapping.

## Attested boot keys

Declare keys and assign each to a container:

```yaml
attested-keys:
  - id: host-ssh
    key: ecdsa-p256
containers:
  - name: workspace
    keys: [host-ssh]
    # Image and other required configuration omitted.
```

Supported algorithms are `ecdsa-p256`, `ed25519`, and `x25519` (key agreement).
Up to 32 keys can be declared, each with exactly one container grant. IDs match
`^[a-z][a-z0-9-]{0,62}$`; `tls` and `hpke` are reserved. Optional numeric `uid`
and `gid` default to 0 and range from 0 to 65534.

Each grant provides read-only files at `/run/tinfoil/keys/<id>/`: owner-only
`private_key.pem` (PKCS#8) and `public_key.pem` (SPKI). A parent `/run` tmpfs is
allowed; mounts overlapping the key subtree are rejected. Keys last for one
CVM boot, surviving container and shim restarts. V3 attestation endorses their
public SPKI under the declared ID. Applications handle protocol-specific formats.
