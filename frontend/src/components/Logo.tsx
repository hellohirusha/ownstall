import { useId } from "react";
import { Link } from "react-router-dom";







const RING_CX = 24;
const RING_CY = 24;
const RING_R_OUT = 14.2;
const RING_R_IN = 8.4;

export function LogoMark({
  size = 32,
  className = "",
}: {
  size?: number;
  className?: string;
}) {


  const maskId = `ownstall-mark-${useId()}`;

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 48 48"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      className={className}
      role="img"
      aria-label="Ownstall"
    >
      <mask id={maskId}>
        <rect width="48" height="48" fill="black" />
        <circle cx={RING_CX} cy={RING_CY} r={RING_R_OUT} fill="white" />
        <circle cx={RING_CX} cy={RING_CY} r={RING_R_IN} fill="black" />
      </mask>

      <rect width="48" height="48" rx="11" fill="var(--logo-background)" />
      <rect
        width="48"
        height="48"
        fill="var(--logo-foreground)"
        mask={`url(#${maskId})`}
      />
    </svg>
  );
}

interface LogoProps {

  linked?: boolean;
  size?: number;

  className?: string;
}

export function Logo({
  linked = true,
  size = 32,
  className = "text-ink-900",
}: LogoProps) {
  const content = (
    <span className="inline-flex items-center gap-2">
      <LogoMark size={size} />
      <span
        className={`font-bold tracking-tight ${className}`}
        style={{ fontSize: size * 0.62 }}
      >
        Ownstall
      </span>
    </span>
  );

  if (!linked) return content;

  return (
    <Link to="/" className="inline-flex items-center" aria-label="Ownstall home">
      {content}
    </Link>
  );
}
