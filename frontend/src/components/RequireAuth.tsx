import { Navigate, useLocation } from "react-router-dom";
import { isSignedIn, LOGIN_PATH, SessionScope } from "../lib/session";

interface RequireAuthProps {
  scope: SessionScope;
  children: React.ReactNode;
}




export function RequireAuth({ scope, children }: RequireAuthProps) {
  const location = useLocation();

  if (!isSignedIn(scope)) {
    return (
      <Navigate
        to={LOGIN_PATH[scope]}
        replace
        state={{ from: location.pathname + location.search }}
      />
    );
  }

  return <>{children}</>;
}
