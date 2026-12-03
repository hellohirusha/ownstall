import { useEffect, useRef, useState } from "react";
import { Link, NavLink, useLocation } from "react-router-dom";
import { Menu, ShoppingCart, Store, User, X } from "lucide-react";
import { Logo } from "./Logo";
import { ThemeToggle } from "./ThemeToggle";
import { useCart } from "../lib/cart";
import {
  getSessionUser,
  isSignedIn,
  SESSION_STATE_CHANGED_EVENT,
} from "../lib/session";

const navLinkClass = ({ isActive }: { isActive: boolean; }) =>
  `px-3 py-2 text-sm font-medium rounded-lg transition-colors ${isActive
    ? "text-brand-700 bg-brand-50"
    : "text-ink-600 hover:text-ink-900 hover:bg-ink-50"
  }`;

const PRIMARY_NAV_LINKS = [
  { to: "/stores", label: "Browse stalls" },
  { to: "/order/track", label: "Track order" },
  { to: "/about", label: "About" },
  { to: "/contact", label: "Contact" },
];

interface SiteHeaderProps {

  showCart?: boolean;
}

export function SiteHeader({ showCart = true }: SiteHeaderProps) {
  const { totalItems } = useCart();
  const { pathname } = useLocation();
  const headerRef = useRef<HTMLElement>(null);
  const [buyer, setBuyer] = useState(() => getSessionUser("buyer"));
  const [sellerSignedIn, setSellerSignedIn] = useState(() =>
    isSignedIn("tenant"),
  );
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const cartCount = totalItems();
  const isLandingPage = pathname === "/";

  useEffect(() => {
    const syncSessionState = () => {
      setBuyer(getSessionUser("buyer"));
      setSellerSignedIn(isSignedIn("tenant"));
    };

    window.addEventListener(SESSION_STATE_CHANGED_EVENT, syncSessionState);
    window.addEventListener("storage", syncSessionState);
    return () => {
      window.removeEventListener(SESSION_STATE_CHANGED_EVENT, syncSessionState);
      window.removeEventListener("storage", syncSessionState);
    };
  }, []);

  useEffect(() => {
    setMobileNavOpen(false);
  }, [pathname]);

  useEffect(() => {
    if (!mobileNavOpen) return;

    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setMobileNavOpen(false);
    };
    const closeOnOutsideClick = (event: PointerEvent) => {
      if (!headerRef.current?.contains(event.target as Node)) {
        setMobileNavOpen(false);
      }
    };

    window.addEventListener("keydown", closeOnEscape);
    document.addEventListener("pointerdown", closeOnOutsideClick);
    return () => {
      window.removeEventListener("keydown", closeOnEscape);
      document.removeEventListener("pointerdown", closeOnOutsideClick);
    };
  }, [mobileNavOpen]);

  return (
    <header
      ref={headerRef}
      className={`sticky top-0 ${mobileNavOpen ? "z-50" : "z-20"}
                  ${isLandingPage ? "" : "border-b border-ink-200"}
                  bg-white/90 backdrop-blur`}
    >
      <div className="mx-auto flex w-full max-w-6xl min-h-16 items-center justify-between gap-2 px-3 sm:gap-4 sm:px-4 xl:max-w-none xl:grid xl:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] xl:px-8">
        <div className="min-w-0 shrink-0 xl:justify-self-start">
          <Logo />
        </div>

        <nav className="hidden md:flex items-center gap-1 xl:justify-self-center">
          {PRIMARY_NAV_LINKS.map(({ to, label }) => (
            <NavLink key={to} to={to} className={navLinkClass}>
              {label}
            </NavLink>
          ))}
        </nav>

        <div className="flex shrink-0 items-center gap-1 sm:gap-2 xl:justify-self-end">
          {showCart && (
            <Link
              to="/cart"
              aria-label={`Cart, ${cartCount} item${cartCount === 1 ? "" : "s"}`}
              className="relative p-2 text-ink-600 hover:text-ink-900 transition-colors"
            >
              <ShoppingCart size={20} />
              {cartCount > 0 && (
                <span
                  className="absolute -top-0.5 -right-0.5 min-w-[18px] h-[18px] px-1
                             bg-brand-600 text-white text-[11px] font-bold rounded-full
                             flex items-center justify-center"
                >
                  {cartCount}
                </span>
              )}
            </Link>
          )}

          {buyer ? (
            <Link
              to="/account"
              aria-label="My account"
              className="flex shrink-0 items-center gap-1.5 px-2 sm:px-3 py-2 text-sm
                         font-medium whitespace-nowrap text-ink-600 hover:text-ink-900 transition-colors"
            >
              <User size={16} />
              <span className="hidden min-[360px]:inline">Account</span>
            </Link>
          ) : !sellerSignedIn ? (
            <Link
              to="/account/login"
              aria-label="Sign in"
              className="flex shrink-0 items-center gap-1.5 px-2 sm:px-3 py-2 text-sm font-medium
                         rounded-lg border border-ink-200 text-ink-600
                         whitespace-nowrap hover:border-ink-400 hover:bg-ink-50
                         hover:text-ink-900 transition-colors"
            >
              <User size={16} />
              <span className="hidden min-[360px]:inline">Sign in</span>
            </Link>
          ) : null}

          {sellerSignedIn ? (
            <Link
              to="/admin/products"
              className="flex shrink-0 items-center gap-1.5 px-2 sm:px-4 py-2 bg-ink-900 hover:bg-ink-800
                         text-white text-sm font-medium rounded-lg transition-colors"
            >
              <Store size={16} />
              <span className="hidden sm:inline">Dashboard</span>
            </Link>
          ) : !buyer && (
            <Link
              to="/signup"
              className="hidden md:inline-flex items-center px-4 py-2 bg-brand-600 hover:bg-brand-700 text-white text-sm
                         font-medium rounded-lg transition-colors whitespace-nowrap"
            >
              Open your stall
            </Link>
          )}

          <button
            type="button"
            aria-label={mobileNavOpen ? "Close navigation" : "Open navigation"}
            aria-expanded={mobileNavOpen}
            aria-controls="mobile-primary-navigation"
            onClick={() => setMobileNavOpen((open) => !open)}
            className="md:hidden shrink-0 p-2 rounded-lg text-ink-600 hover:bg-ink-50
                       hover:text-ink-900 transition-colors"
          >
            {mobileNavOpen ? <X size={20} /> : <Menu size={20} />}
          </button>

          <div className="hidden translate-x-1 md:flex">
            <ThemeToggle />
          </div>
          <div className="translate-x-1 md:hidden">
            <ThemeToggle />
          </div>
        </div>
      </div>

      {mobileNavOpen && (
        <nav
          id="mobile-primary-navigation"
          aria-label="Main navigation"
          className="mobile-menu-dropdown absolute inset-x-0 top-full z-50 border-t
                     border-ink-200 bg-white shadow-xl md:hidden"
        >
          <div className="mx-auto max-w-6xl px-3 py-3 sm:px-4">
            <div className="flex flex-col gap-1">
              {PRIMARY_NAV_LINKS.map(({ to, label }) => (
                <NavLink
                  key={to}
                  to={to}
                  onClick={() => setMobileNavOpen(false)}
                  className={({ isActive }) =>
                    `rounded-lg px-3 py-3 text-base font-semibold transition-colors ${isActive
                      ? "bg-brand-50 text-brand-700"
                      : "text-ink-700 hover:bg-ink-50 hover:text-ink-900"
                    }`
                  }
                >
                  {label}
                </NavLink>
              ))}
            </div>

            {!sellerSignedIn && !buyer && (
              <div className="mt-2 border-t border-ink-200 pt-3">
                <Link
                  to="/signup"
                  onClick={() => setMobileNavOpen(false)}
                  className="inline-flex w-full items-center justify-center gap-2 rounded-lg
                             bg-brand-600 px-4 py-2.5 text-sm font-semibold text-white
                             transition-colors hover:bg-brand-700"
                >
                  <Store size={16} /> Open your stall
                </Link>
              </div>
            )}
          </div>
        </nav>
      )}
    </header>
  );
}
