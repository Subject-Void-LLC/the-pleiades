---
status: beta
---

# CLI reference

Every pleiades subcommand, generated from the same command tree `pleiades <command> --help` renders from (`internal/clispec`). Flags are listed in the order each command's own `flag.FlagSet` declares them; running `--help` against a real binary shows the identical set.

## Options for every command

Written before the command: `pleiades [options] <command> [flags]`.

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --known-hosts | `string` | - | the known_hosts file every SSH connection of this command verifies host keys against, in place of ~/.ssh/known_hosts; it sets PLEIADES_KNOWN_HOSTS for the command and every process it starts, and wins over one already set |

## pleiades init

scaffold a new project in the current directory

`pleiades init [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory to scaffold, made when it does not exist |

`pleiades init`

## pleiades add-host

add a host to the static inventory

`pleiades add-host <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --type | `string` | - | device type (e.g. linux_server, cisco_router) |
| --classify | `string` | - | comma-separated classification path (e.g. linux_server,debian_family,ubuntu), an alternative to --type |
| --tags | `string` | - | comma-separated tags (repeatable); --tag is the same flag |
| --tag | `string` | - | a tag, or several separated by commas (repeatable); --tags is the same flag |
| --set | `key=value` | - | device property as key=value (repeatable) |

`pleiades add-host web01 --type linux_server --tags prod,web`

## pleiades set-host

change an existing host's properties and tags

`pleiades set-host <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --set | `key=value` | - | device property to add or replace, as key=value (repeatable) |
| --unset | `string` | - | device property to remove (repeatable) |
| --tag | `string` | - | tag to add, or several separated by commas (repeatable) |
| --tags | `string` | - | same as --tag |
| --untag | `string` | - | tag to remove, or several separated by commas (repeatable) |

`pleiades set-host web01 --set port=2222`

`pleiades set-host r1 --tag core --untag staging`

`pleiades set-host win01 --set "tls_ca_pem=$(cat ca.pem)"`

## pleiades grant-capability

assert that a device holds a capability an external program defines, with a reason

`pleiades grant-capability <device> <capability> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --reason | `string` | - | why this device holds the capability, recorded with the grant (required) |
| --set | `key=value` | - | grant property as key=value (repeatable) |

`pleiades grant-capability tenancy oci.tenancy_api --set tenancy_ocid=ocid1.tenancy.oc1..aaa --set region=us-ashburn-1 --reason "the lab tenancy"`

## pleiades revoke-capability

take back a device's grant of a capability an external program defines, or every grant one program build probed

`pleiades revoke-capability <device> <capability> | --build <digest> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --build | `string` | - | revoke, on every device, each grant the program build with this digest (sha256:<hex>) probed, keeping every other build's grants and every assertion |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |

`pleiades revoke-capability tenancy oci.tenancy_api`

`pleiades revoke-capability --build sha256:4f2a...`

## pleiades trust-host

trust a device's SSH host keys, read from its VM's console or taken on first connect

`pleiades trust-host <device> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --from-console | `string` | - | the VirtualBox host running the device's VM, whose console log holds its host keys |
| --vm | `string` | - | with --from-console, the VM's name on the host, when it is not the device's |
| --first-connect | `bool` | `false` | trust whatever host keys answer at the device's address, unverified; refused for a device not flagged ephemeral unless --reason says why |
| --reason | `string` | - | with --first-connect on a device not flagged ephemeral (a lab node an import flags), why its keys are trusted unverified; recorded on the device |
| --replace | `bool` | `false` | drop keys already trusted for the device's address that differ, as after a VM is made again |
| --netconf | `bool` | `false` | trust the device's NETCONF listener (its netconf_port, 830 unless set) instead of its SSH one: a NETCONF server may present a key of its own, as IOS XE's does |
| --timeout | `duration` | `5m0s` | how long to wait for the keys |

`pleiades trust-host ubuntu-lab --from-console vengeance`

`pleiades trust-host lab-switch --first-connect`

`pleiades trust-host lab-router --first-connect --netconf`

## pleiades add-credential

store an encrypted credential for a device

`pleiades add-credential <device> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --username | `string` | - | account name to authenticate as |
| --password | `string` | - | password to authenticate with (prompted interactively if --key is also absent and this is empty) |
| --password-stdin | `bool` | `false` | read the password to authenticate with as one line on standard input |
| --password-file | `string` | - | path to a file `pleiades seal` wrote holding the password, opened with this project's seal key or, sealed to a passphrase, with --passphrase or --passphrase-stdin |
| --key | `string` | - | path to a PEM private key file to authenticate with |
| --certificate | `string` | - | path to a PEM client certificate to present, which requires --key; the file holds certificates only, its key going to --key |
| --pfx | `string` | - | path to a PKCS#12 (.pfx/.p12) bundle holding a certificate and its key |
| --passphrase | `bool` | `false` | prompt for the passphrase of the private key, the bundle or a passphrase-sealed --password-file |
| --passphrase-stdin | `bool` | `false` | read the passphrase of the private key, the bundle or a passphrase-sealed --password-file as one line on standard input |
| --enable-password | `bool` | `false` | prompt for the secret a network device asks for to enter privileged mode (Cisco's enable), when this account lands in user mode |
| --enable-password-stdin | `bool` | `false` | read that enable secret as one line on standard input, after the login's own secret when that is piped too |
| --generate | `bool` | `false` | generate a new random key (ed25519 unless --key-type says otherwise) and password, for a machine Pleiades will create; prints the key's type, fingerprint and public key line, never a secret |
| --replace | `bool` | `false` | with --generate, replace a credential already stored for the device |
| --key-type | `string` | `ed25519` | with --generate, the key to make: ed25519, rsa-3072, rsa-4096, ecdsa-p256 or ecdsa-p384 |
| --no-password | `bool` | `false` | with --generate, store the key alone with no password, so a device that refuses the key fails the login instead of taking a password |
| --json | `bool` | `false` | with --generate, print one JSON document instead of text: the key's type, fingerprint and public key line, never a secret |
| --token-stdin | `bool` | `false` | read a bearer token as one line on standard input, for a device whose API takes one (a Kubernetes cluster, a language model provider's API key) |
| --no-device | `bool` | `false` | store the credential for a name no inventory device has (a sync source's account, a device added later), marked unbound; without it such a name is stored with a warning, and from 0.4.0 refused |
| --snmp-community | `bool` | `false` | prompt for an SNMPv1/v2c community, stored apart from the login |
| --snmp-community-stdin | `bool` | `false` | read an SNMPv1/v2c community as one line on standard input |
| --allow-short-community | `bool` | `false` | store a community shorter than 8 characters, which every run then masks by shape only (the configuration lines that hold it), never by value, and warns about |
| --snmp-user | `string` | - | the SNMPv3 USM user name, which --snmp-auth and --snmp-priv belong to; alone it is a noAuthNoPriv user |
| --snmp-auth | `string` | - | the SNMPv3 authentication protocol, its passphrase prompted for: md5, sha, sha224, sha256, sha384, sha512 |
| --snmp-priv | `string` | - | the SNMPv3 privacy protocol, its passphrase prompted for after the authentication one: des, 3des, aes128, aes192, aes256, aes192-reeder, aes256-reeder |
| --snmp-passphrase-stdin | `bool` | `false` | read the SNMPv3 passphrases from standard input instead, one line each, the authentication one first |

`pleiades add-credential web01 --username admin`

`pleiades add-credential win01 --certificate client.pem --key client.key`

`pleiades add-credential cluster1 --token-stdin < token`

`pleiades add-credential ubuntu-lab --username root --generate`

`pleiades add-credential fips-host --username root --generate --key-type ecdsa-p256`

`pleiades add-credential web01 --username root --password-file web01.sealed`

`pleiades add-credential netbox --token-stdin --no-device < token`

`pleiades add-credential core1 --snmp-user monitor --snmp-auth sha256 --snmp-priv aes128`

`pleiades add-credential old-switch --snmp-community-stdin < community`

## pleiades list-credentials

list the project's device credentials by name, account, kind and key fingerprint, marking unbound ones, never a secret

`pleiades list-credentials [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --json | `bool` | `false` | print one JSON document instead of text |

`pleiades list-credentials`

`pleiades list-credentials --json`

## pleiades seal-key

print this project's public seal key, making the key pair on first use

`pleiades seal-key [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --json | `bool` | `false` | print one JSON document instead of text |

`pleiades seal-key`

## pleiades seal

seal a secret into a file only one project's key, or a passphrase, opens

`pleiades seal [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --to | `string` | - | the public seal key to seal to, as `pleiades seal-key` prints it, or @file holding it |
| --passphrase | `bool` | `false` | seal to a passphrase, typed at a prompt, instead of a key |
| --passphrase-stdin | `bool` | `false` | seal to a passphrase read as one line on standard input |
| --secret-stdin | `bool` | `false` | read the secret as one line on standard input instead of a prompt |
| --purpose | `string` | `password` | what the secret is for |
| --out | `string` | - | the file to write, which must not exist |

`pleiades seal --to "$(pleiades seal-key --dir web-proj)" --out web01.sealed`

`pleiades seal --to @web-proj.sealkey --out web01.sealed`

`pleiades seal --passphrase --out web01.sealed`

## pleiades add-registry-credential

store an encrypted account for one container registry, given only to pulls and pushes on that registry

`pleiades add-registry-credential <registry host> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --username | `string` | - | the registry account |
| --password-stdin | `bool` | `false` | read the password or token as one line on standard input |

`pleiades add-registry-credential ghcr.io --username octocat --password-stdin`

`pleiades add-registry-credential registry.example.com:5000 --username deploy`

## pleiades add-database-connection

store a named PostgreSQL connection, its password encrypted, given only to a db.pg task that names it

`pleiades add-database-connection <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --host | `string` | - | the server as the device a task runs on sees it: a name, an address, or its Unix socket directory |
| --port | `int` | `5432` | the server's port |
| --user | `string` | - | the login |
| --password-stdin | `bool` | `false` | read the password as one line on standard input |
| --no-password | `bool` | `false` | send no password (peer or trust authentication) |
| --sslmode | `string` | `verify-full` | verify-full, or disable for a local server (loopback or a socket) |
| --ca-file | `string` | - | a PEM file of the authority the server's certificate must chain to (default: the system's roots) |
| --server-name | `string` | - | the name the server's certificate is checked against, when it is not --host |
| --insecure-transport | `bool` | `false` | allow --sslmode disable to a server that is not local; the password and every row cross that network in the clear |
| --live | `string` | - | comma-separated databases on this server a restore refuses unless the task overrides it |

`pleiades add-database-connection appdb --host db.internal --user app --ca-file db-ca.pem --live app --password-stdin`

`pleiades add-database-connection local --host /var/run/postgresql --user postgres --sslmode disable --no-password`

## pleiades list-database-connections

list the stored database connections, never a password

`pleiades list-database-connections [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --json | `bool` | `false` | print one JSON document instead of text |

`pleiades list-database-connections --json`

## pleiades remove-database-connection

remove a stored database connection

`pleiades remove-database-connection <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |

`pleiades remove-database-connection appdb`

## pleiades add-secret

store one field of a named secret, encrypted, for a runbook to name as {{ secret.<name>.<field> }} in a parameter its method resolves

`pleiades add-secret <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --field | `string` | - | the field of the secret to store, a lowercase identifier |
| --value-stdin | `bool` | `false` | read the value as one line on standard input |
| --value-file | `string` | - | a file `pleiades seal` wrote holding the value |
| --passphrase | `bool` | `false` | prompt for the passphrase of a passphrase-sealed --value-file |
| --passphrase-stdin | `bool` | `false` | read the passphrase of a passphrase-sealed --value-file as one line on standard input |
| --generate | `int` | `0` | generate a random value of this many letters and digits (8 to 128) instead of reading one |
| --replace | `bool` | `false` | replace a value already stored for the field |

`pleiades add-secret dmvpn --field psk --generate 32`

`pleiades add-secret dmvpn --field psk --value-file psk.sealed`

## pleiades list-secrets

list the stored named secrets and their fields, never a value

`pleiades list-secrets [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --json | `bool` | `false` | print one JSON document instead of text |

`pleiades list-secrets --json`

## pleiades remove-secret

remove a stored named secret, or one of its fields

`pleiades remove-secret <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --field | `string` | - | remove only this field; the whole secret when empty |

`pleiades remove-secret dmvpn`

`pleiades remove-secret dmvpn --field psk`

## pleiades remove-host

remove a host from the inventory, and with flags its credential and the known_hosts lines trusting its address; the journal keeps its runs

`pleiades remove-host <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --credential | `bool` | `false` | also remove the host's stored credential |
| --forget-host-keys | `bool` | `false` | also remove the known_hosts lines trusting the host's SSH address and its NETCONF listener's, each unless another device is reached there |
| --leave-references | `bool` | `false` | remove the host even when another host names it in a property (a console node's console_server) |
| --json | `bool` | `false` | print one JSON document instead of text |

`pleiades remove-host br4 --credential --forget-host-keys`

`pleiades remove-host cml --credential --json`

## pleiades remove-credential

remove a device's stored credential, leaving the device in the inventory

`pleiades remove-credential <device> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |

`pleiades remove-credential br4`

## pleiades import-kubeconfig

make one kubeconfig context a kubernetes_cluster device and its stored credential, refusing anything in it that would run a program or read a file

`pleiades import-kubeconfig <device> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --kubeconfig | `string` | - | the kubeconfig to read, or - for standard input; never a default location |
| --context | `string` | - | the context to import; the kubeconfig's current context when empty |
| --replace | `bool` | `false` | replace the connection settings and credential of a cluster already in the inventory |
| --json | `bool` | `false` | print the result as one JSON document |

`pleiades import-kubeconfig desktop --kubeconfig ~/.kube/config --context docker-desktop`

`pleiades import-kubeconfig prod --kubeconfig prod.yaml --replace --json`

## pleiades import-containerlab

make a containerlab lab's nodes generic_ssh devices, from the topology-data.json it wrote on deploy, refusing any node that is not the named lab's

`pleiades import-containerlab [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --topology | `string` | - | containerlab's topology-data.json for the lab, written on deploy |
| --api | `string` | - | instead of --topology: the inventory device of a containerlab API server (onboarded, with its login stored), whose inspect of --lab is read |
| --lab | `string` | - | the lab's name, which the file must be for |
| --nodes | `string` | - | comma-separated nodes to import; every node when empty |
| --username | `string` | - | with --key, the account every node is reached as |
| --key | `string` | - | a private key file stored as every imported node's credential |
| --trust-first-connect | `bool` | `false` | trust whatever host keys answer at each node's address, unverified, as trust-host --first-connect does |
| --onboard | `bool` | `false` | onboard each node once it is imported (needs a credential and trusted host keys) |
| --replace | `bool` | `false` | replace the address of a node already in the inventory as a generic_ssh device |
| --json | `bool` | `false` | print the result as one JSON document |

`pleiades import-containerlab --topology clab-routing-lab/topology-data.json --lab routing-lab --username netops --key keys/id_ed25519 --trust-first-connect --onboard`

`pleiades import-containerlab --topology clab-routing-lab/topology-data.json --lab routing-lab --nodes r1,r2 --replace --json`

`pleiades import-containerlab --api clab-api --lab routing-lab --username netops --key keys/id_ed25519 --onboard`

## pleiades import-cml

make a Cisco Modeling Labs lab's nodes generic_ssh devices at their management addresses, read from the controller's API; an address is the one the controller observed or one --address gives, never one guessed from a configuration

`pleiades import-cml [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --server | `string` | - | the CML controller's base URL, e.g. https://cml.lab |
| --lab | `string` | - | the lab to import, by title or id |
| --nodes | `string` | - | comma-separated nodes to import; every node when empty |
| --address | `string` | - | NODE=IP: the node's management address, where the controller observed none or several (repeatable) |
| --controller | `string` | - | a cml_controller device of this project: its api_base, TLS settings and stored login, in place of --server, --tls-*, --username and the password |
| --username | `string` | - | the controller account to log in as |
| --password-stdin | `bool` | `false` | read the password from the first line of standard input, instead of PLEIADES_CML_PASSWORD |
| --tls-fingerprint | `string` | - | trust only the controller certificate with this SHA-256 fingerprint (sha256:<hex>), whatever its issuer or dates |
| --tls-ca | `string` | - | a PEM file of the CAs the controller's certificate must chain to |
| --allow-plaintext | `bool` | `false` | send the password over plain HTTP to a controller that is not this machine |
| --via | `string` | `ssh` | how the nodes are reached: ssh; telnet for a lab whose nodes run no SSH server (a login crossing in cleartext); or console, through the --controller device's console server, for nodes with no address reachable from here |
| --trust-first-connect | `bool` | `false` | trust whatever host keys answer at each node's address, unverified, as trust-host --first-connect does |
| --onboard | `bool` | `false` | onboard each node once it is imported (needs a credential and trusted host keys) |
| --replace | `bool` | `false` | replace the address of a node already in the inventory as the same device type |
| --json | `bool` | `false` | print the result as one JSON document |

`pleiades import-cml --server https://10.10.20.161 --lab default-lab --username developer --password-stdin --tls-fingerprint sha256:8e57dd2f... < cml.pw`

`pleiades import-cml --server https://cml.lab --lab routing --username admin --tls-ca cml-ca.pem --address R1=10.10.20.171 --nodes R1 --json`

## pleiades import-gns3

make a GNS3 project's nodes console_device devices at their telnet consoles, read from the server's own API (3.x or 2.2), skipping any node without a telnet console

`pleiades import-gns3 [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --server | `string` | - | the GNS3 server's base URL, e.g. http://gns3.lab:3080 |
| --project | `string` | - | the project to import, by name or id |
| --nodes | `string` | - | comma-separated nodes to import; every node when empty |
| --username | `string` | - | the account to log in as (a 3.x server needs one; a 2.2 server takes it as basic auth) |
| --password-stdin | `bool` | `false` | read the password from the first line of standard input, instead of PLEIADES_GNS3_PASSWORD |
| --allow-plaintext | `bool` | `false` | send the password over plain HTTP to a server that is not this machine |
| --replace | `bool` | `false` | replace the console address of a node already in the inventory as a console_device |
| --json | `bool` | `false` | print the result as one JSON document |

`pleiades import-gns3 --server http://127.0.0.1:3080 --project routing-lab --username admin --password-stdin < gns3.pw`

`pleiades import-gns3 --server https://gns3.lab:3080 --project routing-lab --nodes r1,r2 --replace --json`

## pleiades onboard

probe a device over its protocol and record what it proved: a generic device's capabilities, the container engines a host runs, or what a Kubernetes cluster serves

`pleiades onboard <device> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --json | `bool` | `false` | print the result as JSON, in the same model the text shows |
| --timeout | `duration` | `30s` | how long the probe may take |
| --tls-first-use | `bool` | `false` | record the certificate the device presents as its pin (tls_first_use_fingerprint) when nothing in its record trusts it, the way SSH's accept-new records a host key: listed for review, warned about on every use until confirmed with confirm-tls-pin, and never in place of a pin, an authority or a certificate an earlier onboarding verified, so a changed certificate is still refused |

`pleiades onboard edge01`

`pleiades onboard api01 --json`

`pleiades onboard switch01 --tls-first-use`

## pleiades confirm-tls-pin

confirm a pin onboarding recorded on first use, once checked with the device's owner, making it the device's tls_fingerprint

`pleiades confirm-tls-pin <device> <pin> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --json | `bool` | `false` | print the result as one JSON document, in the same model the text shows |

`pleiades confirm-tls-pin switch01 sha256:3a7b...`

`pleiades confirm-tls-pin switch01 sha256:3a7b... --json`

## pleiades validate

check runbooks against the inventory; with none named, every one in runbooks/

`pleiades validate [runbook.yaml ...] [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --tags | `string` | - | run only the tasks carrying one of these tags (comma-separated, repeatable); all, tagged, untagged, always and never keep Ansible's meanings, and a task tagged never runs only when named |
| --skip-tags | `string` | - | leave out the tasks carrying one of these tags, even ones --tags selects (comma-separated, repeatable) |
| --extra-vars | `string` | - | a variable the run will start with, read exactly as run reads it (key=value, key:=yaml or @file.yaml, repeatable); a parameter reading vars.<name> that none of these gives, with no \| default(...), is reported |
| --e | `string` | - | shorthand for --extra-vars |

`pleiades validate`

`pleiades validate runbooks/site.yaml`

`pleiades validate runbooks/*.yaml --tags web`

`pleiades validate runbooks/change.yaml -e candidate=configs/r3.conf`

## pleiades run

build, validate, and run a runbook

`pleiades run <runbook.yaml> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --mode | `string` | `execute` | execute applies changes; check reports what each task would change and changes nothing |
| --verbose | `bool` | `false` | print each task's own output (stdout, exit status, diffs), not just whether it changed |
| --v | `bool` | `false` | shorthand for --verbose |
| --json | `bool` | `false` | print the run as one JSON document on standard output, with every task's output whether or not --verbose is given; the exit status is the text view's |
| --allow-unchecked | `string` | - | a method whose tasks may go unchecked without making the check incomplete (repeatable); the tasks are still listed |
| --tags | `string` | - | run only the tasks carrying one of these tags (comma-separated, repeatable); all, tagged, untagged, always and never keep Ansible's meanings, and a task tagged never runs only when named |
| --skip-tags | `string` | - | leave out the tasks carrying one of these tags, even ones --tags selects (comma-separated, repeatable) |
| --forks | `int` | `5` | how many devices are worked on at once, 1 to 1000; the default is Ansible's own |
| --limit | `string` | - | run on only these of the runbook's hosts: names, tags or globs, comma separated, ! to exclude and & to intersect, as Ansible's --limit; a device a task names outside the hosts is not limited, a task whose target names only hosts the limit leaves out is skipped, naming them, and a limit matching none of the hosts is refused |
| --persist-connections | `bool` | `true` | keep one SSH connection per device open between its tasks; --persist-connections=false logs in afresh for every task, and a device, group or inventory setting persist_connections: false turns it off for its devices whatever this says |
| --setting | `string` | - | a run setting, <method>.<parameter>=<value> (file.remove.check_forbidden=warn), for every task that leaves the parameter out; only a parameter its method declares a run setting, and only one of its choices; the task's own value wins (repeatable) |
| --tls-keylog | `string` | - | write this run's TLS session secrets, in the NSS key log format, to a NEW file outside the project, made mode 0600, so a packet tool (Wireshark's tls.keylog_file) can decrypt a capture of the run's gNMI, RESTCONF and http.request device sessions; the file decrypts them, credentials in gRPC metadata and HTTP headers included, so guard it and delete it once read. Refused before anything runs: a name that exists, a directory that does not, and one inside the project or, with external Collections loaded, inside their directory or a path they may read, each compared by identity, not by name. Not on Windows, which ignores the file's mode. Every run using it warns, at its start and in its report. The command line alone takes it: a Runner never writes a key log |
| --extra-vars | `string` | - | a variable the run starts with, as key=value, key:=yaml or @file.yaml holding a mapping (repeatable); a runbook reads it as vars.<name>, a name given twice is refused, and a runbook reading one none of these gives is refused before any task runs |
| --e | `string` | - | shorthand for --extra-vars |

`pleiades run runbooks/site.yaml`

`pleiades run runbooks/ticket.yaml -e ticket=INC0010001`

`pleiades run runbooks/site.yaml --verbose`

`pleiades run runbooks/site.yaml --mode check --verbose`

`pleiades run runbooks/site.yaml --mode check --allow-unchecked exec.command`

`pleiades run runbooks/site.yaml --tags web --skip-tags slow`

`pleiades run runbooks/site.yaml --limit 'web-*,!web-3'`

`pleiades run runbooks/site.yaml --persist-connections=false`

`pleiades run runbooks/site.yaml --json`

`pleiades run runbooks/gnmi.yaml --tls-keylog ~/gnmi.keylog`

## pleiades adhoc

run one method against a device, a tag or a comma list of devices, or with - (or no hosts at all) one that needs no device, with no runbook written

`pleiades adhoc <hosts | a,b,c | -> <method> [key=value | key:=yaml ...] [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --mode | `string` | `execute` | execute applies changes; check reports what the method would change and changes nothing |
| --verbose | `bool` | `false` | print the method's own output (stdout, exit status, diffs), not just whether it changed |
| --v | `bool` | `false` | shorthand for --verbose |
| --json | `bool` | `false` | print the run as one JSON document on standard output, with the method's output; the exit status is the text view's |
| --allow-unchecked | `string` | - | with --mode check, a method that may go unchecked without making the check incomplete |
| --forks | `int` | `5` | how many devices are worked on at once, 1 to 1000 |
| --limit | `string` | - | run on only these of the hosts given: names, tags or globs, comma separated, ! to exclude and & to intersect, as Ansible's --limit |
| --persist-connections | `bool` | `true` | keep one SSH connection per device open; =false logs in afresh |
| --setting | `string` | - | a run setting, <method>.<parameter>=<value> (file.remove.check_forbidden=warn), for every task that leaves the parameter out; only a parameter its method declares a run setting, and only one of its choices; the task's own value wins (repeatable) |
| --tls-keylog | `string` | - | write this run's TLS session secrets, in the NSS key log format, to a NEW file outside the project, made mode 0600, so a packet tool (Wireshark's tls.keylog_file) can decrypt a capture of the run's gNMI, RESTCONF and http.request device sessions; the file decrypts them, credentials in gRPC metadata and HTTP headers included, so guard it and delete it once read. Refused before anything runs: a name that exists, a directory that does not, and one inside the project or, with external Collections loaded, inside their directory or a path they may read, each compared by identity, not by name. Not on Windows, which ignores the file's mode. Every run using it warns, at its start and in its report. The command line alone takes it: a Runner never writes a key log |
| --timeout | `seconds` | `0` | how long the call may run on each device before it is stopped and fails, as a task's timeout key: whole seconds (40) or a duration (40s, 5m), up to 86400 seconds (0: no bound) |

`pleiades adhoc web01 facts.gather`

`pleiades adhoc build01 exec.command argv:='[make, test]' --timeout 1800`

`pleiades adhoc web exec.command cmd=uptime --verbose`

`pleiades adhoc win01 exec.winrm.shell shell=powershell command='Get-Service WinRM' --json`

`pleiades adhoc web pkg.apt.install name=nginx --mode check`

`pleiades adhoc lab exec.command argv:='[cat, /etc/os-release]'`

`pleiades adhoc br1,br2 net.ios.command command='show crypto ikev2 sa' --json`

`pleiades adhoc net.pcap.summary src=captures/core1-wan.pcap --json`

`pleiades adhoc srl1 net.gnmi.facts --tls-keylog ~/srl1.keylog`

## pleiades rollback

undo a run from its journal: every device it changed, newest change first

`pleiades rollback <run-id> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --mode | `string` | `execute` | execute undoes the changes; check reports what each undo would change and changes nothing |
| --runbook | `string` | - | the runbook the run ran, when a task's undo is its rollback: list; found in DIR/runbooks when unset |
| --leave | `string` | - | a node whose change to leave in place rather than undo (repeatable) |
| --allow-partial | `string` | - | a node whose partial undo to run anyway (repeatable) |
| --allow-unknown | `string` | - | a node whose unknown effect to accept, or unsealed for a journal with no seal (repeatable) |
| --allow-skew | `string` | - | a node whose recorded undo to replay although its Collection's declarations differ from this build's (repeatable) |
| --despite-run | `string` | - | a later run whose changes to the same devices to undo beneath (repeatable) |
| --verbose | `bool` | `false` | print each undo's own output |
| --v | `bool` | `false` | shorthand for --verbose |
| --json | `bool` | `false` | print the rollback as one JSON document, with its plan, or its refusal and why |
| --allow-unchecked | `string` | - | with --mode check, a method that may go unchecked without making the check incomplete |
| --forks | `int` | `5` | how many devices are worked on at once, 1 to 1000 |
| --persist-connections | `bool` | `true` | keep one SSH connection per device open; =false logs in afresh |
| --setting | `string` | - | a run setting, <method>.<parameter>=<value> (file.remove.check_forbidden=warn), for every task that leaves the parameter out; only a parameter its method declares a run setting, and only one of its choices; the task's own value wins (repeatable) |

`pleiades journal list`

`pleiades rollback 063e6492-c80b-4739-9f04-516fce16f706 --mode check`

`pleiades rollback 063e6492-c80b-4739-9f04-516fce16f706 --mode check --setting file.remove.check_forbidden=warn`

`pleiades rollback 063e6492-c80b-4739-9f04-516fce16f706`

`pleiades rollback 063e6492-c80b-4739-9f04-516fce16f706 --leave 'tasks[3]' --json`

## pleiades facts

what this project's runs observed about a host: each fact's current value, or one fact's history, with its kind and the run that saw it; --verify checks the stored values' hash chain; facts baseline and facts drift compare hosts with a baseline (as the first word they are subcommands: a host named baseline or drift is read as pleiades facts -- <host>)

`pleiades facts <host> [<key>] [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --json | `bool` | `false` | print one JSON document instead of text |
| --verify | `bool` | `false` | check the host's fact chain instead of showing its facts; exits non-zero when it is broken |

`pleiades facts web1`

`pleiades facts web1 os.kernel.release --json`

`pleiades facts web1 --verify`

`pleiades facts -- drift`

### pleiades facts baseline

record a named, immutable baseline of each host's current stable facts, or of another host's (--from), sealed under the project's master key with who took it, when and why; every host is checked before any is written, and the whole command is refused when the project has no master key, a host or the source was never gathered, a host already has a baseline of the name, a --keys pattern matches no stable fact, nothing selected could be compared, or --from names one of the hosts

`pleiades facts baseline <hosts> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --inventory | `string` | - | inventory file to read, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --dir | `string` | `.` | project directory |
| --name | `string` | - | the baseline's name, unique per host (letters, digits, '.', '_' and '-'); required |
| --reason | `string` | - | why the baseline is taken, recorded with it; required |
| --from | `string` | - | a host to take the facts from (a golden host); each value is hashed again for the host it is a baseline of, and one carrying a digest keyed for the source alone (hmac_sha256) is recorded not comparable; never one of the hosts. Name the facts with --keys: a host's own facts (its addresses, its machine ID) always differ from another's |
| --keys | `string` | - | the facts to take, comma-separated: a key, or a prefix ending in * (package.*); every stable fact when unset, and a pattern that matches no stable fact is refused. Volatile facts are never taken |

`pleiades facts baseline web --name pre-upgrade --reason 'before the 6.8 kernel upgrade'`

`pleiades facts baseline web2,web3 --name golden --from web1 --keys 'package.*' --reason 'web1 is the reference build'`

### pleiades facts drift

each host's current stable facts against its baseline (its newest unless --baseline names one): in_sync, drifted, unknown (never gathered, its stored facts or baselines do not open, or no key of the baseline could be compared) or no_baseline, then each key added, changed or removed, with when its value was observed and last seen. The store records no absence, so a key the latest gather of its family did not confirm (a package uninstalled since a host's own baseline) is listed as unconfirmed with what it would have been, never as removed, and is not drift: removed is only a golden baseline's key the host never reported. A value holding a digest, or a fact named *_digest, is named, never shown; exits 3 when a host drifted, and 1 when none did but one could not be compared (or a host named has no baseline)

`pleiades facts drift [<hosts>] [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --inventory | `string` | - | inventory file to read, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --dir | `string` | `.` | project directory |
| --baseline | `string` | - | the baseline to compare against, by name; each host's newest when unset |
| --json | `bool` | `false` | print one JSON document instead of text (docs/reference/schemas/facts-drift.json) |

`pleiades facts drift`

`pleiades facts drift web --baseline pre-upgrade --json`

## pleiades journal

list this project's runs, or show one run's journal

`pleiades journal [flags]`

### pleiades journal list

every run recorded in this project, oldest first, with what it changed and whether it was rolled back

`pleiades journal list [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --since | `string` | - | only runs that began this long ago or later (2h, 30m), or at or after this RFC 3339 time |
| --changed | `bool` | `false` | only runs that changed something: the ones a rollback could undo |
| --json | `bool` | `false` | print one JSON document instead of text |

`pleiades journal list --changed --since 4h --json`

### pleiades journal show

one run's journal: each task, its device, how it ended, and the undo it recorded

`pleiades journal show <run-id> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory |
| --json | `bool` | `false` | print one JSON document instead of text |

## pleiades inventory

sync devices from an external source (see 'pleiades inventory --help')

`pleiades inventory [flags]`

### pleiades inventory sync

pull devices from an external source into the local inventory

`pleiades inventory sync [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | project directory holding inventory.yaml |
| --inventory | `string` | - | inventory file to read and write, in place of --dir's inventory.yaml; group_vars/ and host_vars/ are read beside it |
| --vault | `string` | - | directory whose .pleiades/ holds the credential vault (master.key, credentials.yaml, seal.key), in place of --dir's; the journal and facts stay under --dir |
| --plugin | `string` | - | sync plugin to run (see 'pleiades inventory plugins') |
| --endpoint | `string` | - | upstream base URL, overriding the plugin's default |
| --credential | `string` | - | credential store entry to authenticate with, defaulting to the plugin name |
| --page-size | `int` | `0` | how many records to request per upstream page |
| --read-only | `bool` | `false` | refuse every write to the local inventory, reporting what would have changed |
| --insecure-skip-verify | `bool` | `false` | skip TLS certificate verification against the upstream system |
| --set | `string` | - | a plugin-specific setting as key=value, repeatable (see 'pleiades inventory plugins') |
| --adopt | `string` | - | a device added by hand that this sync may take over, by its exact name, repeatable; every other hand-added device under a name the source reports is a conflict left alone |

`pleiades inventory sync --plugin catalyst_center --endpoint https://dnac.example.com`

`pleiades inventory sync --plugin aws --set region=us-east-1`

### pleiades inventory plugins

list the available inventory sync plugins

`pleiades inventory plugins [flags]`

`pleiades inventory plugins`

## pleiades collection

approve, revoke and list the external Collection builds allowed to run (see 'pleiades collection --help')

`pleiades collection [flags]`

### pleiades collection approve

approve a build of a program in PLEIADES_COLLECTIONS_DIR, asking before it runs the program to show what it provides and again before it records the approval

`pleiades collection approve <program> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --digest | `string` | - | approve this build (sha256:<hex>) without inspecting the program, for an image build or a rolling upgrade |
| --yes | `bool` | `false` | answer yes to both questions, still showing what the program provides |
| --size | `key=value` | - | run a method at another size than it declares, as <method>=S, M or L (repeatable) |
| --limits | `key=value` | - | run a method at size XL with these limits, as <method>=memory=16GiB,threads=256,file=8GiB (repeatable) |

`pleiades collection approve note`

`pleiades collection approve note --digest sha256:<64 hex digits>`

`pleiades collection approve search --size search.query=L`

### pleiades collection revoke

withdraw a program's approvals, so it stops running from its next call

`pleiades collection revoke <program> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --digest | `string` | - | withdraw only this build's approval (default: every build of the program) |

`pleiades collection revoke note`

### pleiades collection list

list the external Collection protocols this build speaks and every approved build, who approved it and when

`pleiades collection list [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --describe | `bool` | `false` | also run each approved program's describe, confined as approve does, and show the protocol this build agrees with it: supported, deprecated with the release that removes it, or unsupported |

`pleiades collection list`

`pleiades collection list --describe`

## pleiades ai

sign prompts and decide answers a run held for review: what the ai collection needs a person for (see 'pleiades ai --help')

`pleiades ai [flags]`

### pleiades ai prompt

make a prompt signing key, and sign a prompt bundle with it, at a terminal

`pleiades ai prompt [flags]`

#### pleiades ai prompt keygen

write an Ed25519 signing key outside the project and print the trusted keys entry for it; needs a person at a terminal

`pleiades ai prompt keygen [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --out | `string` | - | the private key file to write (mode 0600), outside the project |
| --uses | `string` | - | the uses the key may sign for, comma separated, for the printed entry |
| --dir | `string` | `.` | project directory |

`pleiades ai prompt keygen --out ~/.config/pleiades/prompts.key --uses triage`

#### pleiades ai prompt sign

show a prompt bundle, parameter set or routing table and, once you type sign, write its detached signature as <bundle.json>.sig; needs a person at a terminal

`pleiades ai prompt sign <bundle.json> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --key | `string` | - | the private key file, as keygen writes it; refused when others can read it |
| --dir | `string` | `.` | project directory, whose ai/trusted-keys.yaml is checked for the key |

`pleiades ai prompt sign ai/prompts/triage.json --key ~/.config/pleiades/prompts.key`

### pleiades ai review

list, show, approve and deny the answers runs held for review (ai/review)

`pleiades ai review [flags]`

#### pleiades ai review list

list every review, newest held first, and any file that fails its own checks

`pleiades ai review list [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --json | `bool` | `false` | print JSON |
| --dir | `string` | `.` | project directory |

`pleiades ai review list`

`pleiades ai review list --json`

#### pleiades ai review show

show one review whole: what was asked of whom, why it was held, and the answer, escaped

`pleiades ai review show <key> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --json | `bool` | `false` | print JSON |
| --dir | `string` | `.` | project directory |

`pleiades ai review show 3f2a9c1e`

#### pleiades ai review approve

show a pending review and, once you type approve, release its answer to the next run that asks the same thing; needs a person at a terminal

`pleiades ai review approve <key> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --comment | `string` | - | why, recorded with the decision |
| --dir | `string` | `.` | project directory |

`pleiades ai review approve 3f2a9c1e --comment "checked against the ticket"`

#### pleiades ai review deny

show a pending review and, once you type deny, fail every run that asks the same thing; needs a person at a terminal

`pleiades ai review deny <key> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --comment | `string` | - | why, recorded with the decision |
| --dir | `string` | `.` | project directory |

`pleiades ai review deny 3f2a9c1e`

## pleiades import

read another platform's export and report what this one would do with it (see 'pleiades import --help')

`pleiades import [flags]`

### pleiades import awx-credential-types

check an AWX credential type export against this platform, before a migration

`pleiades import awx-credential-types <export.json> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --out | `string` | - | directory to write each importable type into as JSON, ready to POST to /credential-types |
| --quiet | `bool` | `false` | report only the types this platform would not import |

`pleiades import awx-credential-types credential_types.json`

`pleiades import awx-credential-types --out ./types credential_types.json`

## pleiades forge

authoring and migration tooling (see 'pleiades forge --help')

`pleiades forge [flags]`

### pleiades forge new-device

generate a new vendor device-type package

`pleiades forge new-device <vendor> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | repository directory to write the generated package into |
| --type | `string` | - | the full record.RegisterType key (e.g. cisco_router) |
| --capabilities | `string` | - | comma-separated vendor baseline capability names (e.g. AptCapable,SSHTransportCapable) |
| --skip-existing | `bool` | `false` | leave an already-generated entry alone instead of refusing, for regenerating a catalog in place |

### pleiades forge new-collection

generate a new namespaced Collection method package

`pleiades forge new-collection <namespace.method> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | repository directory to write the generated package into |
| --capabilities | `string` | - | comma-separated required capability names (e.g. AptCapable) |
| --transports | `string` | - | comma-separated supported transport names (e.g. ssh) |
| --requires-elevation | `bool` | `false` | whether this method needs elevated privileges on the target device |
| --site | `string` | `target` | where the method's code runs: target (on or against the device), controller (in the host process) or hybrid |
| --device | `string` | `required` | whether the method acts on a device: required, optional (decided per call by a DeviceCall the generated file stubs) or none |
| --engine-version | `string` | - | minimum core engine version constraint (unparsed, e.g. >=1.0.0) |
| --alternatives-json | `string` | - | the kinds of device the method serves, as a JSON list of pkg/collection.Alternative objects (name, supportedTransports, requiredCapabilities), or @path to read it from a file |
| --doc-json | `string` | - | reference documentation as a JSON pkg/collection.Doc object, or @path to read it from a file |
| --skip-existing | `bool` | `false` | leave an already-generated entry alone instead of refusing, for regenerating a catalog in place |

`pleiades forge new-collection net.junos.config --capabilities SSHTransportCapable --transports ssh`

`pleiades forge new-collection net.junos.config --doc-json @junos-config-doc.json`

### pleiades forge new-plugin

generate a new inventory sync plugin package

`pleiades forge new-plugin <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | repository directory to write the generated package into |
| --description | `string` | - | one-line help text describing the upstream system this plugin reads |
| --endpoint | `string` | - | default upstream base URL (e.g. https://sandboxdnac.cisco.com) |
| --read-only | `bool` | `false` | declare the upstream authoritative and never written back |
| --requires-credentials | `bool` | `false` | declare that Connect resolves a credential, so the plugin is built with the project credential store |
| --settings-json | `string` | - | per-deployment settings as a JSON list of syncplugin.SettingSpec objects, or @path to read it from a file |
| --skip-existing | `bool` | `false` | leave an already-generated entry alone instead of refusing, for regenerating a catalog in place |

`pleiades forge new-plugin netbox --description "reads devices from a NetBox instance" --requires-credentials`

`pleiades forge new-plugin gcp --description "reads Compute Engine instances" --requires-credentials --settings-json '[{"name":"project","description":"the GCP project to read from","required":true}]'`

### pleiades forge new-view

generate a new web UI view resource package

`pleiades forge new-view <name> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | repository directory to write the generated package into |
| --title | `string` | - | page heading and document title for this view |
| --summary | `string` | - | one line rendered under the heading |
| --nav-label | `string` | - | sidebar text (defaults to the uppercased title) |
| --nav-order | `int` | `70` | sidebar position; built-in views use 10 through 60 |

`pleiades forge new-view access-reviews --title "Access Reviews" --summary "Who approved what, and when."`

### pleiades forge new-external

generate a buildable external Collection program providing one method

`pleiades forge new-external <namespace.method> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | - | directory to write the program into (default: the method name with its dots as hyphens) |
| --no-go-mod | `bool` | `false` | write no go.mod, so the program joins the Go module around it instead of being a module of its own |
| --capability | `string` | - | a capability the program defines as data, <namespace>.<name> in the method's namespace: its definition and a probe that grants it are written, and the method requires it |
| --script | `string` | - | a script for the method to run, embedded in the program so its approved digest covers it; the method acts on no device and is handed no credential |
| --interpreter | `string` | - | the absolute path of the program that runs --script, for example /usr/bin/python3; it is outside the approved digest |

`pleiades forge new-external acme.motd.read`

`pleiades forge new-external acme.motd.read --capability acme.motd_host`

`pleiades forge new-external acme.report.build --script build.py --interpreter /usr/bin/python3`

### pleiades forge new-filter

generate a new pkg/filters function and its starter test

`pleiades forge new-filter <GoName> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --dir | `string` | `.` | repository directory to write the generated files into |
| --cel-name | `string` | - | the bare name after "filters." in a runbook condition, e.g. cidrToNetmask |
| --category | `string` | - | the filter category this belongs to (network, structured data, string/encoding/path, and so on), e.g. network |
| --summary | `string` | - | one sentence describing what this filter does |
| --param | `string` | - | one argument: name:goType, or name:goType:celType for a type filterscaffold does not know; repeatable |
| --return | `string` | - | this filter's result: goType, or goType:celType for a type filterscaffold does not know |
| --skip-existing | `bool` | `false` | leave an already-generated entry alone instead of refusing, for regenerating a catalog in place |

`pleiades forge new-filter CIDRToNetmask --cel-name cidrToNetmask --category network --summary "converts a CIDR prefix length to its dotted-decimal netmask." --param cidr:string --return string`

### pleiades forge migrate-playbook

convert an Ansible playbook into native runbooks, with a report of everything a person must finish; exits 3 when anything needs one

`pleiades forge migrate-playbook <playbook.yml> [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --out | `string` | `runbooks` | directory to write the converted runbooks into, created when missing |
| --json | `bool` | `false` | print the migration report as JSON, the same model the text view renders |
| --force | `bool` | `false` | replace runbooks an earlier conversion wrote |

`pleiades forge migrate-playbook site.yml`

`pleiades forge migrate-playbook playbooks/web.yml --out runbooks --json`

## pleiades doc

look up a Collection method's or a device type's reference from the live registry (see 'pleiades doc --help')

`pleiades doc [fqcn | device type] [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --list | `bool` | `false` | list every registered FQCN, or those in one namespace if fqcn is given as a prefix |
| --snippet | `bool` | `false` | print a paste-ready runbook task stanza for fqcn |
| --json | `bool` | `false` | print the full catalog, or one fqcn's Manifest, as JSON |
| --dir | `string` | `.` | project directory whose external Collections are read, as run --dir |
| --create-skill | `bool` | `false` | create SKILL.md in the current directory, a skill an AI agent reads to learn The Pleiades: its commands, how a runbook is written, and every built-in method |

`pleiades doc --create-skill`

`pleiades doc --list`

`pleiades doc --list net.catalyst`

`pleiades doc net.catalyst.device_facts`

`pleiades doc --snippet net.catalyst.device_facts`

`pleiades doc --json net.catalyst.device_facts`

`pleiades doc cisco_router`

## pleiades version

print the pleiades version and the external Collection protocols it speaks

`pleiades version [flags]`

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| --json | `bool` | `false` | print the version, release name and external Collection protocols as one JSON document (docs/reference/schemas/version.json) |

`pleiades version`

`pleiades version --json`

