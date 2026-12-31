# Hosted Portr server

The setup for the hosted service: the dashboard on `app.portr.dev` and tunnels
on `portr.space`. To run Portr for yourself, follow the
[server guide](https://portr.dev/docs/server) instead.

It needs a Portr version that has `PORTR_HOSTED`, `PORTR_TUNNEL_DOMAIN` and
`PORTR_MAX_CLIENTS_PER_TUNNEL`.

| Part | Where |
|---|---|
| Dashboard, tunnel server and Caddy | One Ubuntu 24.04 server, 4 GB, DigitalOcean Bangalore |
| Database | Managed PostgreSQL, 1 GB, same region and private network |
| Backup copies | A bucket at a different company |
| DNS | Cloudflare, records only |

Caddy faces the internet directly, because customers' own domains must reach the
same server. Keep Cloudflare's proxy off (grey cloud) for every record below, and
leave `PORTR_CLIENT_IP_HEADER` unset.

## 1. Create the services

1. Create the server with your SSH key, and give it a reserved IP address.
2. Create a cloud firewall and attach it to the server. Allow all outgoing
   traffic, and only this incoming traffic:

   | Port | From |
   |---|---|
   | TCP 80, 443, 30001-40001 | Everyone |
   | TCP 22 | Your own address |

3. Create the PostgreSQL cluster, version 16 to 18, in the same private network.
   Under **Network Access**, make the server its only trusted source. Download
   the CA certificate.
4. Create a private bucket at the backup provider. Delete files after 30 days
   with a lifecycle rule, and lock new files for 7 days if the provider can.
   Create a key for this bucket that can only upload files.
5. In Cloudflare, create a token for the `portr.space` zone only, with
   **Zone: Read** and **DNS: Edit**.
6. Add these DNS records:

   | Name | Type | Value |
   |---|---|---|
   | `app.portr.dev` | A | The reserved IP address |
   | `portr.space` | A | The reserved IP address |
   | `*.portr.space` | A | The reserved IP address |
   | `*.domains.portr.space` | A | The reserved IP address |

   The last one is where customers point their own domains.
7. Make `support@portr.dev` receive mail, for example by forwarding it to your
   own inbox, and send it a test message from another address. The website, the
   legal pages and the dashboard give customers this address for payments, lost
   accounts, suspended teams, privacy and harmful tunnels.

## 2. Make the backup key

On your own computer, not the server, install [age](https://age-encryption.org)
and run:

```bash
age-keygen -o portr-backup.key
```

Keep `portr-backup.key` in a password manager and one other safe place. Without
it, no backup can be opened. The server only gets the public key it prints.

## 3. Prepare the server

As root on the server:

```bash
git clone https://github.com/amalshaji/portr /opt/portr
cd /opt/portr/deploy/hosted
./host/setup.sh
```

This installs Docker, closes every other port, turns off password logins, turns
on security updates, keeps logs for 30 days and schedules the backups.

## 4. Create the database users

```bash
apt-get install -y postgresql-client
psql "<admin connection string>" -f database.sql
```

Use two different long passwords made of letters and numbers.

## 5. Fill in the settings

```bash
umask 077
cp env.example .env
cp server.env.example server.env
cp caddy.env.example caddy.env
cp backup.env.example backup.env
mkdir -p secrets    # put the database's CA certificate in secrets/db-ca.crt
chmod 755 secrets && chmod 644 secrets/db-ca.crt
```

Fill in each file. Use the database's private host name. Before starting, check
that its certificate is accepted:

```bash
set -a; . ./backup.env; set +a
PGSSLROOTCERT=secrets/db-ca.crt psql -c 'select 1'
```

### Payments

Leave the Razorpay settings empty during the beta. They are required before
public signup. Portr doesn't start with Razorpay keys but no webhook secret.

In Razorpay's dashboard, add a webhook for
`https://app.portr.dev/api/v1/razorpay/webhook` with all subscription events, and
choose a long random secret for it. Test mode and live mode each have their own
keys, webhook and webhook secret, so change all three settings together.

After adding or changing the webhook, make one payment and check that its invoice
appears in the team's billing page. With a wrong secret, Portr refuses every
message, and the monitoring notices only when the first renewal is missing.

Test payments turn on real plans. Before you use live keys, make sure that no team
still has a plan from a test payment.

## 6. Start

```bash
docker compose build
docker compose --profile backup build
docker compose up -d
docker compose ps
```

Then check it:

```bash
curl https://app.portr.dev/api/v1/readiness     # on any computer
./check-ports.py app.portr.dev                  # on any computer but the server
systemctl start portr-backup.service            # on the server
journalctl -u portr-backup.service -n 20
```

Run the port check again after every change to the firewall or `compose.yaml`.

## 7. Turn on monitoring

The monitoring service runs at another company, so it still works when this
server doesn't. These files need a service that offers website checks, heartbeats
that accept `/fail`, and a status page on your own domain.
[Better Stack](https://betterstack.com/uptime) has all three. Check that its free
plan allows business use.

1. Add website checks for:

   | Address | Expect | Notices |
   |---|---|---|
   | `https://app.portr.dev/api/v1/readiness` | Status 200 | Dashboard or database down |
   | `https://uptime.portr.space` | The text `portr tunnel ok` | Tunnels down, wrong DNS, or a bad certificate |

2. Add heartbeats, and put their addresses in the files shown:

   | Setting | Expected every | Alerts about |
   |---|---|---|
   | `HEARTBEAT_SERVER` in `monitor.env` | 5 minutes, 10 late | Disk, memory, a stopped service, or the whole server |
   | `HEARTBEAT_DATABASE` in `monitor.env` | 5 minutes, 10 late | Portr can't use the database |
   | `HEARTBEAT_CERTIFICATES` in `monitor.env` | 5 minutes, 10 late | A bad certificate, or one with under 10 days left |
   | `HEARTBEAT_EMAIL` in `monitor.env` | 1 day, 2 hours late | Portr can't send email |
   | `HEARTBEAT_PAYMENTS` in `monitor.env` | 5 minutes, 10 late | Missing payment messages, and payment errors that need you. Add it together with Razorpay's keys |
   | `BACKUP_PING_URL` in `backup.env` | 6 hours, 1 hour late | No new backup |

3. Start the test tunnel. Customers can't use the name `uptime`, only Portr
   staff can. Create a new account just for this tunnel, not your own, so you can
   replace its key without affecting anything else. Add it to Portr's own team.
   The first two commands below make it staff and give the team a plan, because a
   team without one can't open tunnels. Then sign in as it, reserve `uptime` and
   copy its key:

   ```bash
   docker compose exec dashboard ./portrd make-superuser <the account's email>
   docker compose exec dashboard ./portrd give-plan <the team's name in its dashboard address> team
   cp monitor.env.example monitor.env
   cp canary.example.yaml secrets/canary.yaml    # add the key
   sed -i 's/^COMPOSE_PROFILES=.*/COMPOSE_PROFILES=canary/' .env
   docker compose up -d
   systemctl start portr-monitor.service portr-monitor-email.service
   journalctl -u portr-monitor.service -n 20
   ```

4. In DigitalOcean, add alerts for the database's disk, memory and CPU at 80%.
5. Create the status page with two parts, Dashboard and Tunnels, from the two
   website checks. Point `status.portr.dev` at it.

An alert about payment errors stays until you have dealt with them, because each
one is logged only once. The alert names the kind of error. See the details, with
the team and the payment, then delete the file to end the alert:

```bash
cat /var/lib/portr-monitor/payment-problems
rm /var/lib/portr-monitor/payment-problems
```

"No message from Razorpay about a payment that was due" ends by itself once the
message arrives. Look at the webhook in Razorpay's dashboard first: it shows which
messages Portr refused, and can send them again.

Before launch, check that a real failure reaches you. Each of these should send
an alert within about 15 minutes:

```bash
docker compose stop caddy      # tunnels, dashboard and certificates
docker compose start caddy
docker compose stop canary     # tunnels only
docker compose start canary
```

## Update

The dashboard and the tunnel server are the same program, started as two
services. Updating the dashboard doesn't touch open tunnels. Set
`DASHBOARD_VERSION` in `.env`, then:

```bash
systemctl start portr-backup.service
docker compose pull dashboard && docker compose up -d dashboard
```

If the release also changes the tunnel server, set `TUNNEL_VERSION` to the same
version afterwards. Never make it newer than the dashboard, because the dashboard
updates the database for both:

```bash
docker compose pull tunnel && docker compose up -d
```

This drops open tunnels for a few seconds, and clients reconnect by themselves.
To go back, set the old version again. If the update changed the database,
restore the backup too.

## Customers' own domains

Caddy gets a certificate for a customer's domain the first time someone opens it.
Before that, and before it loads a saved one after a restart, it asks the tunnel
server whether the domain is verified. If the tunnel server is down at that
moment, the domain doesn't open until it is back.

The certificates are in the `caddy_data` volume. Don't delete it: Caddy would ask
for all of them again and could reach Let's Encrypt's limits.

## Limits for each tunnel

`compose.yaml` limits how many connections a TCP tunnel and how many requests an
HTTP tunnel can have at once, and how many clients can serve one HTTP tunnel
(`pool_size` in the client config). The numbers there are temporary. Before
launch, run a load test on the real server and set the final ones.

After changing the Caddyfile, run `docker compose restart caddy`.

## Restore a backup

There are two kinds of backup. The database provider keeps 7 days, which is the
quickest way back from a mistake. The copies in the bucket are for when the
provider or the account is gone.

Practise this before launch and every few months, on a machine other than the
server:

1. Create an empty PostgreSQL cluster and run `database.sql` on it.
2. Download the newest file from the bucket.
3. Run this from `deploy/hosted`, with the new cluster's details:

   ```bash
   docker build -t portr-backup backup
   docker run --rm \
     -e PGHOST=... -e PGPORT=... -e PGDATABASE=portr \
     -e PGUSER=portr -e PGPASSWORD=... -e PGSSLMODE=require \
     -v "$PWD/backup.dump.age:/backup.age:ro" \
     -v "$PWD/portr-backup.key:/age.key:ro" \
     portr-backup restore.sh /backup.age /age.key
   ```

It refuses to touch a database that already has tables. Both files must be
readable by the container's user, so run `chmod 644` on them first and delete
them afterwards.

## Test changes to these files

`./test.sh` needs only Docker. It checks the configs, opens a customer's domain
through restarts of Caddy and Portr, then backs up a sample database and restores
it into an empty one.
