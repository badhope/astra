import sys

active, idle = sys.argv[1], sys.argv[2]

TM = """stream {{
    log_format astra_stream '$remote_addr -> $upstream_addr $status $bytes_sent/$bytes_received ${{session_time}}s';
    access_log /var/log/nginx/astra-stream.log astra_stream;

    upstream astra_backend {{
        server 127.0.0.1:{active} max_fails=2 fail_timeout=10s;
        server 127.0.0.1:{idle} backup max_fails=2 fail_timeout=10s;
    }}

    server {{
        listen 127.0.0.1:3000;
        proxy_pass astra_backend;
        proxy_connect_timeout 3s;
        proxy_timeout 300s;
        proxy_socket_keepalive on;
    }}
}}
"""

with open("/etc/nginx/stream.d/astra.conf", "w") as f:
    f.write(TM.format(active=active, idle=idle))
print("stream conf: primary=%s backup=%s" % (active, idle))
