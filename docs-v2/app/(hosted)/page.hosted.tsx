import type { Metadata } from "next";
import { Home } from "@/components/site/home";

const title = "Portr - Give localhost a public URL";
const description =
  "Share what you’re building with your team, a client or a webhook. HTTP, WebSocket and TCP tunnels with request inspection and replay.";

export const metadata: Metadata = {
  title: { absolute: title },
  description,
  openGraph: { title, description, url: "https://portr.dev", images: "/og.png" },
  twitter: { card: "summary_large_image", title, description, images: "/og.png" },
};

export default function HomePage() {
  return <Home />;
}
