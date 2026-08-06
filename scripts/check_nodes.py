# -*- coding: utf-8 -*-
import sqlite3, sys, io
sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding='utf-8', errors='replace')
con = sqlite3.connect('data/gateway.db')
cur = con.cursor()
print('=== 全部节点状态 ===')
for r in cur.execute("SELECT status, COUNT(*) FROM nodes GROUP BY status ORDER BY status"):
    print(r)
print()
print('=== 按协议+状态 ===')
for r in cur.execute("SELECT protocol, status, COUNT(*) FROM nodes GROUP BY protocol, status ORDER BY protocol, status"):
    print(r)
print()
print('=== down / probing 节点 ===')
for r in cur.execute("SELECT id, protocol, status, fail_count, name, server, port FROM nodes WHERE status IN ('down','probing')"):
    print(r)
print()
print('=== online 节点按延迟排序(前15) ===')
for r in cur.execute("SELECT id, protocol, latency_ms, name FROM nodes WHERE status='online' ORDER BY latency_ms LIMIT 15"):
    print(r)
