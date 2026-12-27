# CAD recovery on a persistent Linux VM

The existing production data must be restored before opening the replacement to officers. Starting with an empty data directory creates a new installation, not a recovery of existing calls, people, reports, sessions or account bindings.

The portable deployment is `deploy/vm/compose.yaml`. It runs the existing CAD image and a Caddy HTTPS proxy on a Linux VM with a persistent disk. The database and configuration directory is `/srv/las-cad/data`; TLS state uses Docker volumes. The backend receives no directly published port.

## Recovery status

The encrypted-export workflow is `.github/workflows/recover-las-cad.yml`. It uploads only age-encrypted data, never a plaintext operational backup. Its recipient's private key is stored on the operator's Windows computer under `%LOCALAPPDATA%/Lakes Area Security/CAD-Recovery/las-cad-x25519.agekey`, with access limited to the current Windows user. The private key must not be committed or uploaded with the encrypted archive.

At preparation time, the source Fly organization is suspended and refuses active-VM access, so an exported backup has **not** been verified. A previous Fly snapshot request is not proof of a completed, downloaded or restorable recovery archive. Do not delete the Fly app, volume or snapshots. Recover the original data through normal provider access, an existing local backup, or provider support.

## Restore and start

Use an Ubuntu VM with at least 1 GB memory and enough persistent disk for the data, Docker image and an independent recovery copy. Oracle Always Free compute with a 50 GB eligible boot disk is a candidate, subject to account eligibility and capacity. Select Always Free resources explicitly; trial credits alone do not establish ongoing free hosting. Oracle may reclaim idle free VMs, so retain an independent backup.

1. Install Docker Engine and its Compose plugin from the official Docker packages.
2. Decrypt and validate the recovery archive on the operator's computer using age. Transfer the archive to the VM over authenticated SSH. Keep plaintext data private.
3. Create `/srv/las-cad/data` with mode `0700`, and extract the verified archive there. Confirm the existing ledger, user store and configuration files are present before startup.
4. Check out the approved `codex/las-branding` release on the VM and run `docker compose -f deploy/vm/compose.yaml build`, then `docker compose -f deploy/vm/compose.yaml up -d`.
5. Permit inbound TCP 80/443 and UDP 443; restrict SSH to the operator or use the provider's authenticated console. Point the CAD and citation DNS records to the new server only after data restoration and backend health checks. Caddy obtains HTTPS certificates automatically.
6. Verify `/api/health`, `/api/version`, existing administrator sign-in, unit bindings, record/call/report totals and MDT sync. Test the public citation host's private-API rejection. Connect Stripe using the admin form and verify webhook delivery before claiming payments are operational.

Do not reset existing accounts, replace the ledger with synthetic fixtures, or allow two writable servers to operate independently with the same production dataset.
