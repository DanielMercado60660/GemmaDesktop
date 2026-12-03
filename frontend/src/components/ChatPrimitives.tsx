import { memo } from "react";
import { ArrowUpRight } from "lucide-react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { openExternal } from "../bridge";
import { cn } from "./ui";

export function Orb({ large = false }: { large?: boolean }) {
  return (
    <div className={cn("orb", large && "orb-large")} aria-hidden="true">
      <svg viewBox="0 0 100 100">
        <defs>
          <linearGradient
            id={large ? "orb-lg" : "orb-sm"}
            x1="0"
            y1="0"
            x2="1"
            y2="1"
          >
            <stop stopColor="#89c1ff" />
            <stop offset=".5" stopColor="#5488ff" />
            <stop offset="1" stopColor="#8a75ff" />
          </linearGradient>
        </defs>
        {[0, 45, 90, 135].map((a) => (
          <ellipse
            key={a}
            cx="50"
            cy="50"
            rx="20"
            ry="39"
            transform={`rotate(${a} 50 50)`}
            fill="none"
            stroke={`url(#${large ? "orb-lg" : "orb-sm"})`}
            strokeWidth={large ? "1" : "1.5"}
            strokeDasharray="1.3 6"
            strokeLinecap="round"
          />
        ))}
        <circle cx="50" cy="50" r="5" fill="#72a6ff" />
        <circle cx="50" cy="11" r="2.4" fill="#aed3ff" />
        <circle cx="79" cy="76" r="2" fill="#7c91ff" />
      </svg>
    </div>
  );
}

export const SafeMarkdown = memo(function SafeMarkdown({
  text,
  onLinkError,
}: {
  text: string;
  onLinkError: (message: string) => void;
}) {
  return (
    <ReactMarkdown
      remarkPlugins={[remarkGfm]}
      skipHtml
      components={{
        a: ({ href, children }) => (
          <button
            className="markdown-link"
            onClick={async () => {
              if (href)
                try {
                  await openExternal(href);
                } catch (error) {
                  onLinkError((error as Error).message);
                }
            }}
          >
            {children}
            <ArrowUpRight size={11} />
          </button>
        ),
        img: ({ alt }) => (
          <span className="inline-image-label">
            [Image: {alt || "attachment"}]
          </span>
        ),
      }}
    >
      {text}
    </ReactMarkdown>
  );
});
