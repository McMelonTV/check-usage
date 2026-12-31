#!/usr/bin/env bash
# Runs one group inside the container: gives the fake providers trusted certificates, then starts the cases.
set -euo pipefail

mkdir /ca /b
cd /ca
names=$(sed 's/^/DNS:/' /parity/hosts | paste -sd,)
sed 's/^/127.0.0.1 /' /parity/hosts >> /etc/hosts
openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=Parity test CA" -keyout ca.key -out ca.pem 2> /dev/null
openssl req -newkey rsa:2048 -nodes -subj /CN=chatgpt.com -keyout srv.key -out srv.csr 2> /dev/null
openssl x509 -req -in srv.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 30 -out srv.pem \
  -extfile <(printf 'subjectAltName=%s\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\n' "$names") 2> /dev/null
openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=localhost -keyout self.key -out self.pem 2> /dev/null
cat ca.pem >> /etc/ssl/certs/ca-certificates.crt

export PYTHONPATH=/parity PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 LANG=C.UTF-8
python3 "/parity/cases/$1.py" "$2"
echo finished
