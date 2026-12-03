import { gql } from "@apollo/client";
import { useQuery } from "@apollo/client/react";
import { useParams } from "react-router-dom";

export const GET_PUBLIC_STORE = gql`
  query GetStoreBySubdomain($subdomain: String!) {
    store(subdomain: $subdomain) {
      id
      name
      subdomain
      logoUrl
    }
  }
`;

interface Store {
  id: string;
  name: string;
  subdomain: string;
  logoUrl: string | null;
}

export function useStore() {
  const { subdomain = "" } = useParams<{ subdomain: string; }>();

  const { data, loading, error, refetch } = useQuery<{
    store?: Store | null;
  }>(GET_PUBLIC_STORE, {
    variables: { subdomain },
    skip: !subdomain,
  });

  return {
    store: data?.store,
    subdomain,
    loading,
    error,
    refetch,
  };
}
