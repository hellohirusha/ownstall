import { Navigate } from "react-router-dom";
import { HOME_PATH, isSignedIn, SessionScope } from "../lib/session";

interface RequireSignedOutProps {
  scope: SessionScope;
  children: React.ReactNode;
}

export function RequireSignedOut({ scope, children }: RequireSignedOutProps) {
  if (isSignedIn(scope)) {
    return <Navigate to={HOME_PATH[scope]} replace />;
  }

  return <>{children}</>;
}
