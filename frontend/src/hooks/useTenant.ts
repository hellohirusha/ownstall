import { gql } from "@apollo/client";
import { useQuery } from "@apollo/client/react";

const GET_TENANT = gql`
  query GetTenantBySubdomain($subdomain: String!) {
    tenant(subdomain: $subdomain) {
      id
      name
      subdomain
      plan
    }
  }
`;

export function useTenant() {



  let subdomain =
    new URLSearchParams(window.location.search).get("store") || "";

  if (!subdomain) {
    const parts = window.location.hostname.split(".");
    if (parts.length >= 3) {
      subdomain = parts[0];
    } else {
      subdomain = localStorage.getItem("demo_subdomain") || "";
    }
  } else {

    localStorage.setItem("demo_subdomain", subdomain);
  }

  const { data, loading, error } = useQuery<{
    tenant?: { id: string; name: string; subdomain: string; plan: string; };
  }>(GET_TENANT, {
    variables: { subdomain },
    skip: !subdomain,
  });

  return {
    tenant: data?.tenant,
    subdomain,
    loading,
    error,
  };
}
