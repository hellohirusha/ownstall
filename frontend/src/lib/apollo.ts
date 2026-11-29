import {
  ApolloClient,
  InMemoryCache,
  createHttpLink,
  from,
  ServerError,
} from "@apollo/client";
import { setContext } from "@apollo/client/link/context";
import { onError } from "@apollo/client/link/error";
import { EMPTY, from as observableFrom } from "rxjs";
import { mergeMap } from "rxjs/operators";

import {
  clearSession,
  currentScope,
  getAccessToken,
  isSignedIn,
  LOGIN_PATH,
  refreshAccessToken,
} from "./session";


const httpLink = createHttpLink({
  uri: process.env.REACT_APP_GRAPHQL_URL || "http://localhost:8080/query",
});




const authLink = setContext((_, { headers }) => {
  const token = getAccessToken(currentScope());
  if (!token) return { headers };
  return {
    headers: { ...headers, authorization: `Bearer ${token}` },
  };
});






const errorLink = onError(({ error, operation, forward }) => {
  if (!ServerError.is(error) || error.statusCode !== 401) return;

  const scope = currentScope();



  if (!isSignedIn(scope)) return;

  return observableFrom(refreshAccessToken(scope)).pipe(
    mergeMap((token) => {
      if (!token) {
        clearSession(scope);
        window.location.href = LOGIN_PATH[scope];
        return EMPTY;
      }

      operation.setContext(({ headers = {} }: { headers?: object; }) => ({
        headers: { ...headers, authorization: `Bearer ${token}` },
      }));

      return forward(operation);
    }),
  );
});


export const apolloClient = new ApolloClient({
  link: from([errorLink, authLink, httpLink]),
  cache: new InMemoryCache({
    typePolicies: {
      Product: {

        keyFields: ["id"],
      },
      Store: {
        keyFields: ["id"],
      },
    },
  }),
  defaultOptions: {
    watchQuery: {


      fetchPolicy: "cache-and-network",
    },
  },
});
