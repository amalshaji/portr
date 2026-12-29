#!/usr/bin/env python3
"""Check from another machine that a hosted Portr server exposes only what it should.

    ./check-ports.py <server address>

Ports 80 and 443 must answer. Every other port outside the TCP tunnel range must
not. SSH is reported apart, because the firewall may let your own address in.
"""

import asyncio
import sys

REQUIRED = {80, 443}
TUNNELS = range(30001, 40002)
SSH = 22
TIMEOUT = 2
PARALLEL = 1000


async def is_open(host: str, port: int, slots: asyncio.Semaphore) -> bool:
    async with slots:
        try:
            _, writer = await asyncio.wait_for(
                asyncio.open_connection(host, port), TIMEOUT
            )
        except (ConnectionRefusedError, TimeoutError, asyncio.TimeoutError):
            return False
        writer.close()
        return True


async def main(host: str) -> int:
    slots = asyncio.Semaphore(PARALLEL)
    ports = [port for port in range(1, 65536) if port not in TUNNELS]
    results = await asyncio.gather(*(is_open(host, port, slots) for port in ports))
    found = {port for port, answered in zip(ports, results) if answered}

    missing = sorted(REQUIRED - found)
    unexpected = sorted(found - REQUIRED - {SSH})
    if SSH in found:
        print("note: port 22 answers this address. Check that it doesn't answer others.")
    if missing:
        print("not answering:", *missing)
    if unexpected:
        print("open but should not be:", *unexpected)
    if missing or unexpected:
        return 1
    print("ok: only the web ports answer")
    return 0


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    sys.exit(asyncio.run(main(sys.argv[1])))
