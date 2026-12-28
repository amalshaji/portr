"use client";

import { Check, Copy, Lock } from "lucide-react";
import { type CSSProperties, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { TUNNEL_DOMAIN } from "@/lib/hosted";
import { cn } from "@/lib/utils";
import { Mark } from "./mark";

const traffic = [
  ["GET", "/api/orders/42", 200],
  ["POST", "/webhooks/razorpay", 200],
  ["GET", "/health", 200],
  ["POST", "/api/login", 401],
  ["GET", "/api/products", 200],
  ["PUT", "/api/cart", 204],
  ["GET", "/assets/app.css", 304],
] as const;

const toSubdomain = (name: string) =>
  name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 1400);
    return () => clearTimeout(timer);
  }, [copied]);

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  return (
    <Button
      variant="ghost"
      size="icon"
      className="-mr-2 text-muted-foreground"
      aria-label={copied ? "Copied" : "Copy command"}
      onClick={copy}
    >
      {copied ? <Check /> : <Copy />}
    </Button>
  );
}

function Portal() {
  const routes = [
    { className: "top-0 left-1/2 -translate-x-1/2 md:hidden", path: "M5 128 L5 0" },
    { className: "top-1/2 left-0 max-md:hidden", path: "M200 0 L0 0" },
  ];

  return (
    <div
      className="relative flex h-32 items-center justify-center md:h-auto"
      role="img"
      aria-label="Requests travel from the public address through Portr to your machine"
    >
      <span className="absolute h-full w-0.5 bg-(--live) md:h-0.5 md:w-full" />
      {routes.flatMap(({ className, path }) =>
        [0, 1.8].map((delay) => (
          <i
            key={`${path}-${delay}`}
            className={cn(
              "portr-site__packet absolute size-2.5 rounded-full bg-foreground",
              className,
            )}
            style={
              {
                "--route": `path('${path}')`,
                animationDelay: `-${delay}s`,
              } as CSSProperties
            }
          />
        )),
      )}
      <span className="relative flex size-24 items-center justify-center rounded-full border bg-background md:size-28">
        <Mark className="size-14 md:size-16" />
      </span>
    </div>
  );
}

/** Change the port or the name and the public address follows. */
export function TunnelDemo() {
  const [port, setPort] = useState("3000");
  const [name, setName] = useState("checkout-api");
  const [latest, setLatest] = useState<number>(traffic.length);

  useEffect(() => {
    const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
    const timer = setInterval(() => {
      if (!reducedMotion.matches && !document.hidden) setLatest((n) => n + 1);
    }, 2400);
    return () => clearInterval(timer);
  }, []);

  const localPort = port || "3000";
  const subdomain = toSubdomain(name) || "your-name";
  const rows = [0, 1, 2, 3].map((age) => latest - age);
  const field =
    "rounded-sm border-b border-dashed border-muted-foreground bg-transparent max-sm:text-base";

  return (
    <div className="grid items-stretch md:grid-cols-[minmax(0,1fr)_200px_minmax(0,1fr)]">
      <div className="flex flex-col rounded-xl border bg-background">
        <p className="border-b px-5 py-3 text-sm text-muted-foreground">
          Your machine
        </p>
        <div className="flex-1 px-5 py-5 font-mono text-[14px] leading-8">
          <div className="flex items-center gap-2">
            <div className="flex-1 overflow-x-auto sm:whitespace-nowrap">
              portr http{" "}
              <input
                aria-label="Local port"
                inputMode="numeric"
                value={port}
                maxLength={5}
                style={{ width: "5.5ch" }}
                className={field}
                onChange={(e) => setPort(e.target.value.replace(/\D/g, ""))}
              />{" "}
              <span className="whitespace-nowrap">
                -s{" "}
                <input
                  aria-label="Subdomain"
                  autoCapitalize="none"
                  autoComplete="off"
                  spellCheck={false}
                  value={name}
                  maxLength={22}
                  style={{ width: `${Math.max(name.length, 4) + 0.5}ch` }}
                  className={field}
                  onChange={(e) => setName(e.target.value.toLowerCase())}
                />
              </span>
            </div>
            <CopyButton text={`portr http ${localPort} -s ${subdomain}`} />
          </div>
          <p className="text-muted-foreground">Tunnel online</p>
          <p className="truncate text-muted-foreground">
            Forwarding to localhost:{localPort}
          </p>
        </div>
        <p className="px-5 pb-5 text-sm text-muted-foreground">
          Try it: change the port or the name.
        </p>
      </div>

      <Portal />

      <div className="flex flex-col overflow-hidden rounded-xl border bg-background">
        <div className="flex items-center gap-2 border-b px-5 py-3 text-sm">
          <Lock
            className="size-3.5 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
          <span className="truncate" data-testid="public-address">
            https://<b className="font-medium">{subdomain}</b>.{TUNNEL_DOMAIN}
          </span>
        </div>
        <ul
          aria-label="Example requests"
          className="flex-1 py-2 font-mono text-[13px]"
        >
          {rows.map((n, i) => {
            const [method, path, status] = traffic[n % traffic.length];
            return (
              <li
                key={n}
                className={cn(
                  "grid h-8 grid-cols-[3.2rem_minmax(0,1fr)_auto] items-center gap-3 px-5 pointer-coarse:h-10",
                  i === 0 && latest > traffic.length && "portr-site__new-row",
                )}
              >
                <span className="text-muted-foreground">{method}</span>
                <span className="truncate">{path}</span>
                <span className={status >= 400 ? "text-destructive" : ""}>
                  {status}
                </span>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}
