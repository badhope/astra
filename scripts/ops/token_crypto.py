#!/usr/bin/env python3
"""Decrypt Astra API tokens stored by the app as enc:v1 AES-GCM values."""
import base64
import sqlite3

DB = "/opt/astra/one-api.db"
KEY_FILE = "/etc/astra-token.key"
PREFIX = "enc:v1:"


def _key():
    raw = open(KEY_FILE, "rb").read().strip()
    try:
        key = base64.b64decode(raw)
    except Exception:
        key = base64.urlsafe_b64decode(raw + b"=" * ((4 - len(raw) % 4) % 4))
    if len(key) != 32:
        raise ValueError("bad token key length")
    return key


def decrypt_token(stored):
    if not stored or not str(stored).startswith(PREFIX):
        return stored
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    payload = base64.urlsafe_b64decode(
        stored[len(PREFIX):] + "=" * ((4 - len(stored[len(PREFIX):]) % 4) % 4)
    )
    return AESGCM(_key()).decrypt(payload[:12], payload[12:], None).decode("utf-8")


def token_key(token_id):
    con = sqlite3.connect(DB, timeout=10)
    row = con.execute("SELECT key FROM tokens WHERE id=?", (token_id,)).fetchone()
    con.close()
    if not row:
        raise KeyError("token id not found")
    return decrypt_token(row[0])


def token_key_by_name(name, status=1, group=None):
    con = sqlite3.connect(DB, timeout=10)
    if group is not None:
        row = con.execute(
            'SELECT key FROM tokens WHERE name=? AND status=? AND "group"=?', (name, status, group)
        ).fetchone()
    else:
        row = con.execute("SELECT key FROM tokens WHERE name=? AND status=?", (name, status)).fetchone()
    con.close()
    if not row:
        raise KeyError("token not found: " + name)
    key = decrypt_token(row[0])
    if key and not key.startswith("sk-"):
        key = "sk-" + key
    return key