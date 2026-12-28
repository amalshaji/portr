import "@fontsource-variable/dm-sans";
import "./site.css";
import Link from "next/link";
import type { ReactNode } from "react";
import { buttonVariants } from "@/components/ui/button";
import { LOGIN_URL, REPO_URL, SIGNUP_URL } from "@/lib/hosted";
import { hostedSite, LEGAL_PAGES, legalPages } from "@/lib/legal-pages";
import { cn } from "@/lib/utils";
import { Mark } from "./mark";

function Wordmark() {
  return (
    <Link
      href="/"
      aria-label="Portr home"
      className="flex h-9 items-center gap-2 rounded-md text-[17px] font-semibold tracking-tight pointer-coarse:h-11"
    >
      <Mark /> Portr
    </Link>
  );
}

const footerLinks = [
  ...(hostedSite ? [["Pricing", "/pricing"]] : []),
  ["Docs", "/docs"],
  ["Self-host", "/docs/server"],
  ["GitHub", REPO_URL],
  ...(legalPages ? LEGAL_PAGES : []),
];

export function Site({ children }: { children: ReactNode }) {
  const navLink = buttonVariants({ variant: "ghost" });

  return (
    <div className="portr-site">
      <header className="sticky top-0 z-30 border-b bg-background">
        <div className="portr-site__wrap flex h-16 items-center gap-1">
          <Wordmark />
          <nav aria-label="Main" className="ml-4 hidden items-center sm:flex">
            {hostedSite && (
              <Link className={navLink} href="/pricing">
                Pricing
              </Link>
            )}
            <Link className={navLink} href="/docs">
              Docs
            </Link>
            <a className={navLink} href={REPO_URL}>
              GitHub
            </a>
          </nav>
          {hostedSite && (
            <div className="ml-auto flex items-center gap-2">
              <Link className={cn(navLink, "sm:hidden")} href="/pricing">
                Pricing
              </Link>
              <a
                className={cn(
                  buttonVariants({ variant: "outline" }),
                  "hidden sm:inline-flex",
                )}
                href={LOGIN_URL}
              >
                Log in
              </a>
              <a className={buttonVariants()} href={SIGNUP_URL}>
                Sign up
              </a>
            </div>
          )}
        </div>
      </header>
      <main>{children}</main>
      <footer className="border-t">
        <div className="portr-site__wrap flex flex-wrap items-center justify-between gap-x-8 gap-y-3 py-8 text-sm text-muted-foreground">
          <Wordmark />
          <nav aria-label="Footer" className="flex flex-wrap gap-x-6">
            {footerLinks.map(([label, href]) => (
              <Link
                key={label}
                href={href}
                className="flex h-11 items-center hover:text-foreground"
              >
                {label}
              </Link>
            ))}
            {hostedSite && (
              <a
                href={LOGIN_URL}
                className="flex h-11 items-center hover:text-foreground sm:hidden"
              >
                Log in
              </a>
            )}
          </nav>
        </div>
      </footer>
    </div>
  );
}
