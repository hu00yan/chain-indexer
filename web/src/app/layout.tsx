import type { Metadata } from "next";
import { GeistSans } from "geist/font/sans";
import { GeistMono } from "geist/font/mono";
import "./globals.css";

export const metadata: Metadata = {
  title: "chain-indexer",
  description: "Base EVM chain indexer · token & pool analytics",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html
      lang="en"
      data-theme="dark"
      className={`${GeistSans.variable} ${GeistMono.variable}`}
      suppressHydrationWarning
    >
      <head>
        <script
          dangerouslySetInnerHTML={{
            __html: `(function(){try{var t=localStorage.getItem('chain-indexer-theme');if(t==='light'||t==='dark')document.documentElement.dataset.theme=t;var l=localStorage.getItem('chain-indexer-locale');if(l==='zh-CN'||l==='en')document.documentElement.lang=l;var s=localStorage.getItem('chain-indexer-sign');if(s==='green-up'||s==='red-up')document.documentElement.dataset.sign=s;else document.documentElement.dataset.sign='green-up';}catch(e){}})();`,
          }}
        />
      </head>
      <body className="theme-shell font-sans antialiased">{children}</body>
    </html>
  );
}
