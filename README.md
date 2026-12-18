![Greenbone Logo](https://www.greenbone.net/wp-content/uploads/gb_new-logo_horizontal_rgb_small.png)

# OpenSight Notification Service <!-- omit in toc -->

[![codecov](https://codecov.io/github/greenbone/opensight-notification-service/graph/badge.svg?token=BE6ExbOYqE)](https://codecov.io/github/greenbone/opensight-notification-service)

The Notification Service allows to display all notifications in a central place in the frontend. All OpenSight backend
services can use it to send notifications to the user.

## Table of Contents <!-- omit in toc -->

- [Usage](#usage)
- [Requirements](#requirements)
- [Configuration](#configuration)
- [Running](#running)
    - [Running non-containerized service](#running-non-containerized-service)
- [Build](#build)
- [Testing](#testing)
- [Maintainer](#maintainer)
- [License](#license)

## Usage

The Notification Service is intended to be deployed along the others openSight services on the appliance. The service
provides a REST API. See the [OpenApi definition](api/notificationservice/notificationservice_swagger.yaml) for details.
You can view them e.g. in the [Swagger Editor](https://editor.swagger.io/).

Backend services can send notifications via the `Create Notification` endpoint. Those notifications can then be
retrieved via `List Notifications` to provide them to the user.

## Requirements

To run the service and its dependencies on your local machine you need a working installation
of [docker](https://docs.docker.com/engine/install/) and `make`.

For running the Notification Service outside of docker the latest version of [go](https://go.dev/doc/install) must be
installed.

## Configuration

The service is configured via environment variables. Refer to the [Config](pkg/config/config.go) for the available
options and their defaults.

The secret `DB_PASSWORD` can be also passed by file. Simply pass the path to the file containing the secret to the
service by appending `_FILE` to the env var name, i.e. `DB_PASSWORD_FILE`. If the secret is supplied in both ways, the
one directly passed by env var takes precedence.

### SMTP transport security

Use the SMTP host and port provided by your administrator. The service uses
the configured port for both connection checks and delivery.

- **SMTP enforced TLS on** requires a verified TLS connection before
  authentication or delivery. If the server sends an SMTP greeting, the
  service requires STARTTLS. If the server waits for the client to start
  TLS, the service uses implicit TLS. Both modes work on any configured
  port, including 465. The service waits up to one second for a greeting
  before trying implicit TLS.
- **SMTP enforced TLS off** uses plaintext SMTP even when the server offers
  STARTTLS. Only use this setting on trusted networks.

Upgrades leave the saved TLS flag unchanged. This version uses plaintext
immediately for existing channels with enforcement off. The previous version
required STARTTLS with the switch off and implicit TLS with it on. During
a rolling upgrade, each instance uses its own transport behavior. For a relay
that requires STARTTLS, enable enforcement and test the connection on the
upgraded service. Older instances cannot use that setting for STARTTLS.

Authenticated channels need a password on creation. Omit the password on
edits to reuse it for the same host, port and username. Changing any of
these or disabling TLS requires re-entering the password. Saved connection
checks also accept an empty password for reuse. Upgrading preserves stored
credentials, including those on channels with authentication disabled.
This version ignores those inactive credentials and clears them when you
save with authentication disabled. The previous version stored credentials
without performing SMTP AUTH. Use **Test connection** to verify saved
credentials and **Edit Password** to replace missing or invalid ones.

Both versions use database schema version 7 and the same credential format.
Keep the database encryption key and salt the same across instances. Older
non-positive size limits count as unset. A form opened on the previous
version can save those values unchanged. New limits must be positive.

On encrypted connections, the service prefers PLAIN
and LOGIN over NTLM. It never uses PLAIN or LOGIN on an unencrypted connection
or retries rejected credentials with another mechanism.

## Running

> The following instructions are targeted at openSight developers. As end user the services should be run in
> orchestration with the other openSight services, which is not in the scope of this readme.

Before starting the services you need to set the environment variable `DB_PASSWORD` for the database password. This
password is set (only) on the first start of the database, so make sure to use the same password on consecutive runs.
All other configuration parameters are already set in the docker compose files.

Then you can start the notification service and the required dependent service [Postgres](https://www.postgresql.org/)
with

```sh
# make sure the `DB_PASSWORD` environment variable is set
make start-services
```

The port of the notification service is forwarded, so you can access its API directly from the host machine at the base
url http://localhost:8085/api/notification-service. A convenient way to interact with the service are the Swagger docs
served by the running service at URL http://localhost:8085/docs/notification-service/notification-service/index.html.

### Running non-containerized service

If you are actively developing it might be more convenient to run the notification service directly on the host machine.

First start the containerized database with

```sh
docker compose up -d
```

Then load the configuration parameters into environment variables and start the notification service:

```sh
# make sure the `DB_PASSWORD` environment variable is set beforehand
source set_env_vars_local_setup.sh && go run ./cmd/notification-service
```

From here everything is identical to the docker compose setup.

If there are errors regarding the database, verify that it is running with `docker ps` (should show a running container
for postgres).

## Build

> Refer to [Makefile](./Makefile) to get an overview of all commands

To build run `make build`. The rest API docs can be generated with `make api-docs`.

## Testing

Run `make` before pushing. It regenerates mocks and API documentation, runs
lint and govulncheck, builds the service, and runs the tests with PostgreSQL
via Docker Compose. Review any generated changes before committing.

To run just the tests, use

```shell
make test
```

## Maintainer

This project is maintained by [Greenbone AG][Greenbone]

## License

Copyright (C) 2024 [Greenbone AG][Greenbone]

Licensed under the [GNU Affero General Public License v3.0 or later](LICENSE).

[Greenbone]: https://www.greenbone.net/
