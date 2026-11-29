import { createContext, useContext } from "react";

export const AuthContext = createContext<{
  setAuthenticated: (value: boolean) => void;
}>({ setAuthenticated: () => {} });

export const useAuth = () => useContext(AuthContext);
