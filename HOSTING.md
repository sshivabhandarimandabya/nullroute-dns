# Host NullRoute DNS for free

This guide shows how to run NullRoute DNS at no cost.

- **A. Run it on your own computer** for a test. Free, about 5 minutes.
- **B. Run it on a free cloud server** so phones and laptops can use it from anywhere. Free, about 30 minutes.
- **C. Other free options.** A card is required; see the note at the end.

The zip file includes a built dashboard in `web/dist`, so you do not need Node.js to run the server. If you clone the Git repository instead, build the dashboard once with `cd web && npm ci && npm run build` (Node 24 or newer).

The filter lists in `lists/dist` are a small seed (125 entries). Step B6 shows how to download real lists.

Free offers and limits below were checked in December 2026. Check the provider's page before you sign up.

---

## A. Run it on your own computer (free)

### A1. With Docker (recommended)

Requirements: Docker Desktop (Windows, macOS) or Docker Engine with the Compose plugin (Linux).

1. Unzip the file and open a terminal in the `nullroutedns` folder.
2. Copy `.env.example` to `.env`.
3. Edit `.env` and set these lines:

   ```dotenv
   PUBLIC_URL=http://localhost:8080
   DOH_BASE_URL=
   TRUST_PROXY=0
   ```

4. Start it:

   ```sh
   docker compose up -d --build
   ```

5. Open <http://localhost:8080>, click **Create Account**, and save the four-word key.
6. Stop it with `docker compose down`. Your data stays in the `nullroute-data` Docker volume.

`.env.example` turns on the four reference resolver pools. To turn a pool off, set its line (for example `UPSTREAM_DNS_PRIVACY`) to `none` (or leave it empty). Devices that select a provider without a pool use `UPSTREAM_DNS`.

This setup uses plain HTTP and is for a local test only. Phones and other devices need the HTTPS setup in part B.

### A2. Without Docker (Go only)

Requirements: Go 1.27.5 or newer (the version in `server/go.mod`).

1. Unzip the file and open a terminal in the `nullroutedns` folder.
2. Build the server:

   ```sh
   cd server
   go build -o bin/nullroutedns-server ./cmd/nullroutedns-server
   cd ..
   ```

3. Start it from the `nullroutedns` folder:

   ```sh
   ./server/bin/nullroutedns-server
   ```

   The defaults are `PUBLIC_URL=http://localhost:8080`, data in `./data`, lists in `./lists/dist`, and the built dashboard in `./web/dist`. On Windows, run `server\bin\nullroutedns-server.exe`.
4. Open <http://localhost:8080>. Press Ctrl+C to stop it.

The binary does not read `.env`. Set variables on the command line when you need them:

```sh
UPSTREAM_DNS_PRIVACY=udp://1.1.1.1:53,udp://9.9.9.9:53 ./server/bin/nullroutedns-server
```

---

## B. Run it on a free cloud server (always on)

You need a small Linux server that stays on and has a public IP address, a free domain name, and about 30 minutes. Pick one free server:

| Provider | Free server | Limits | Card |
| --- | --- | --- | --- |
| Oracle Cloud Always Free | Arm `VM.Standard.A1.Flex`: up to 2 OCPU and 12 GB memory in total; or AMD `VM.Standard.E2.1.Micro` (1 GB memory), up to 2 instances | 200 GB disk, 10 TB outbound traffic per month | Yes, for identity check |
| Google Cloud free tier | One `e2-micro` (1 GB memory) in `us-west1`, `us-central1`, or `us-east1` | 30 GB standard disk, 1 GB outbound traffic per month | Yes, for the billing account |

Both stay free with no end date if you stay inside the limits. Do not turn on paid features. Arm capacity on Oracle is often full. If you cannot create an Arm server, try another availability domain, use the AMD micro shape, or use Google Cloud instead.

### B1. Create the server

- Image: Ubuntu 24.04 LTS (or newer). The build works on x86 and Arm.
- **Oracle Cloud:** Compute → Instances → Create instance. Pick a shape above, keep "Assign a public IPv4 address", and save the SSH key file. Write down the public IP address.
- **Google Cloud:** Compute Engine → VM instances → Create instance. Pick one of the three free regions and machine type `e2-micro`. In Boot disk, change the disk type to **Standard persistent disk** (the default Balanced disk is not in the free tier) and keep 30 GB. Pick Ubuntu 24.04 LTS. Under "Firewall", allow HTTP and HTTPS traffic. Write down the external IP address.

If you plan to stop or recreate the server, use a static IP (Google Cloud: VPC network → IP addresses → change the external IP to Static; Oracle Cloud: use a reserved public IP). Otherwise the address can change, and your domain name will point to the old server.

### B2. Open ports 80 and 443 in the cloud firewall

Caddy needs TCP ports 80 and 443 to get a free HTTPS certificate and to serve the dashboard and DoH.

- **Oracle Cloud:** open the subnet's Security List (or Network Security Group) and add ingress rules for source `0.0.0.0/0`, TCP destination ports `80` and `443`. Step B4 also opens these ports inside the Ubuntu instance.
- **Google Cloud:** check that the VPC firewall allows ingress TCP `80` and `443` from `0.0.0.0/0` to this VM. The "Allow HTTP traffic" and "Allow HTTPS traffic" checkboxes add network tags that match the default firewall rules. If those rules are missing, create one rule for TCP `80,443`.

You only need TCP port 853 if you want DNS-over-TLS. It is off by default.

### B3. Get a free domain name

DuckDNS gives you a free name such as `myroute.duckdns.org`.

1. Go to <https://www.duckdns.org> and sign in.
2. Create a subdomain, for example `myroute`.
3. Put the public IP address of your server in the "current ip" field and click "update ip".
4. Check that the name points to your server: `ping myroute.duckdns.org` shows the IP address.
5. Check the extra name: `ping dns.myroute.duckdns.org`.
   - If it shows the same IP address, do nothing. Caddy will get certificates for both names.
   - If it does not resolve, add this line to `.env` in step B7: `CADDYFILE=./deploy/Caddyfile.single`. Caddy will serve only the main name, and DoH still works at `/dns-query/<device-id>`.

If the server's public IP changes later, update it on DuckDNS, then run `docker compose --profile caddy restart caddy`.

If you own a domain, you can use it instead: add A records for `your-domain` and `dns.your-domain` that point to the server IP address.

### B4. Connect to the server and install Docker

- **Oracle Cloud:** `ssh -i <your-key-file> ubuntu@<SERVER_IP>`
- **Google Cloud:** click **SSH** next to the VM in the console, or use `gcloud compute ssh`.

Install Docker:

```sh
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker $USER
```

Close the SSH session and connect again (or run `newgrp docker`) so that `docker` works without `sudo`.

**Oracle Cloud only:** Ubuntu images on Oracle also block ports in the instance firewall. Run:

```sh
sudo iptables -I INPUT -p tcp --dport 80 -j ACCEPT
sudo iptables -I INPUT -p tcp --dport 443 -j ACCEPT
sudo DEBIAN_FRONTEND=noninteractive apt-get update
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y iptables-persistent
sudo netfilter-persistent save
```

**Server with 1 GB memory only** (Google e2-micro or Oracle AMD micro): add 2 GB of swap before the build so the web build does not run out of memory:

```sh
sudo fallocate -l 2G /swapfile
sudo chmod 600 /swapfile
sudo mkswap /swapfile
sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
```

### B5. Copy the zip to the server and unpack it

On your computer, in the folder that holds `nullroutedns.zip`:

- **Oracle Cloud:** `scp -i <your-key-file> nullroutedns.zip ubuntu@<SERVER_IP>:~/`
- **Google Cloud:** run `gcloud compute scp nullroutedns.zip <INSTANCE_NAME>:~/`, or upload the zip from the browser SSH window.

On the server:

```sh
sudo apt-get update
sudo apt-get install -y unzip python3
unzip nullroutedns.zip
cd nullroutedns
```

### B6. (Recommended) Download real filter lists

The zip has a small seed catalog. For real ad blocking, download the full public lists. This needs internet and takes a few minutes:

```sh
python3 lists/build_lists.py --dist lists/dist --allow-partial
```

You can skip this step for a test. `BLUEPRINT.md` describes the daily list refresh.

### B7. Write the settings file

```sh
cp .env.example .env
nano .env
```

Change these lines (use your own name in place of `myroute.duckdns.org`):

```dotenv
DOMAIN=myroute.duckdns.org
PUBLIC_URL=https://myroute.duckdns.org
DOH_BASE_URL=https://myroute.duckdns.org/dns-query
DOH_HOSTS=
TRUST_PROXY=1
```

If `dns.myroute.duckdns.org` did not resolve in step B3, also add:

```dotenv
CADDYFILE=./deploy/Caddyfile.single
```

Keep the other lines as they are. In particular:

- `UPSTREAM_DNS` is the default resolver pool.
- The four `UPSTREAM_DNS_*` lines turn on the reference pools for the per-device DNS provider setting. Set one to `none` (or leave it empty) to turn that pool off.
- `ACCOUNT_KEY_PEPPER` is optional. If it is empty, the server creates a random secret in the data volume. If you set it, keep it safe and never change it, because it protects every account key.
- `RELEASE_REPO` and `CLIENT_LATEST_VERSION` are for the one-line client install commands. They work after you publish the client on your own GitHub repository (see B9).

Save the file. In nano: press Ctrl+O, Enter, then Ctrl+X.

### B8. Start the service with automatic HTTPS

```sh
docker compose --profile caddy up -d --build
```

The first build downloads images and builds the dashboard and server. It takes about 5–15 minutes (longer on a 1 GB server). Caddy then gets free Let's Encrypt certificates and serves HTTPS.

Check the status:

```sh
docker compose ps
docker compose logs --tail=30 caddy
curl -I https://myroute.duckdns.org
```

Open `https://myroute.duckdns.org`, click **Create Account**, save the four-word key somewhere safe (there is no reset), and create a device. The **Connect** dialog shows the DoH URL: `https://myroute.duckdns.org/dns-query/<device-id>`.

### B9. Use it on your devices

Do these steps on your own device, not on the server.

- **iPhone / iPad:** open `https://myroute.duckdns.org` in Safari on the iPhone or iPad and sign in with your account key. Open the Connect dialog, choose iOS, and download the Apple profile. You can also download the profile on a computer and send it to the device (for example by AirDrop or email). Install it in Settings → General → VPN & Device Management. iOS shows an "unverified" warning because the profile is not signed.
- **Chrome / Edge / Firefox:** open the browser's secure DNS (DNS over HTTPS) setting, choose Custom, and paste the DoH URL. This covers that browser only.
- **Windows (all apps):** install Go 1.25 or newer from <https://go.dev/dl/>. Open PowerShell as Administrator in the unzipped `nullroutedns` folder and run:

  ```powershell
  cd client
  go build -o nullroutedns.exe .
  .\nullroutedns.exe install -profile <device-id> -server https://myroute.duckdns.org/dns-query -api-server https://myroute.duckdns.org
  ```

- **macOS / Linux (all apps):** install Go 1.25 or newer. In a terminal in the unzipped `nullroutedns` folder, run:

  ```sh
  cd client && go build -o nullroutedns .
  sudo ./nullroutedns install -profile <device-id> -server https://myroute.duckdns.org/dns-query -api-server https://myroute.duckdns.org
  ```

  The client runs a local DNS proxy on `127.0.0.1:53` and points system DNS at it. To get live rule updates, pass your account key with `-token-file <path>` (see `client/README.md`).

  The one-line install commands in the Connect dialog need your own GitHub repository with a published client release (pushing a tag such as `v0.1.0` runs the client release workflow). Set `RELEASE_REPO` and `CLIENT_LATEST_VERSION` in `.env` after you publish it.
- **Android:** Android's built-in Private DNS uses DNS-over-TLS, which is off by default here. Use the DoH URL in Chrome or Firefox, or a DoH client app. For DNS-over-TLS, enable the optional DoT listener with a certificate (see `BLUEPRINT.md`).
- **Router:** if it accepts a DoH URL, paste the DoH URL.

### B10. Day-to-day notes

- Rebuild after changing files: run `docker compose --profile caddy up -d --build` in the `nullroutedns` folder.
- Refresh filter lists: run `python3 lists/build_lists.py --dist lists/dist --allow-partial` again. The server reloads changed lists within 2 minutes because `./lists/dist` is mounted into the container.
- Docker restarts the containers after a reboot (`restart: unless-stopped`).
- Back up the `nullroute-data` Docker volume and `.env`.
- Keep `PUBLIC_URL` equal to the address in the browser (scheme and host, no trailing slash). It sets the DoH URLs, the Apple profile, and the `Secure` cookie flag. If it is wrong, login can fail or the dashboard shows wrong URLs.

### Troubleshooting

| Problem | Fix |
| --- | --- |
| Caddy cannot get a certificate | Check that `myroute.duckdns.org` resolves to the server IP, and that TCP 80 and 443 are open in the cloud firewall and the VM firewall. Test from another network. |
| `dns.myroute.duckdns.org` does not resolve | Add `CADDYFILE=./deploy/Caddyfile.single` to `.env`, then run `docker compose --profile caddy up -d`. |
| The site worked before, but not after a restart | The server's public IP changed. Update DuckDNS with the new IP, then run `docker compose --profile caddy restart caddy`. Use a static or reserved IP to prevent this. |
| Browser shows 502 Bad Gateway | The server is still starting. Run `docker compose logs -f app`. |
| Login does not stick, or the DoH/install URLs show the wrong name | `PUBLIC_URL` in `.env` does not match the browser URL. Fix it and run `docker compose --profile caddy up -d`. |
| "Cross-origin request rejected" | Open the site at the `PUBLIC_URL` address, not the raw IP or another name. Then restart with `docker compose --profile caddy up -d`. |
| Build fails or is killed on a 1 GB server | Add swap (B4), or build on a larger machine, or use Oracle's Arm shape. |
| DoH URL returns 404 | The device id is wrong. Copy the full DoH URL from the Connect dialog. |

---

## C. Other free options (a card is required)

Free app platforms such as **Fly.io** (Free plan: $5 of usage each month with a card on file; HTTPS on `*.fly.dev`; a small machine plus a 1 GB volume fits inside the credit) and **Northflank Sandbox** can run this Dockerfile with a persistent volume. They need a card, and their plans and volume setup change often, so this guide gives no steps for them. Use part B for the fully documented free path.
