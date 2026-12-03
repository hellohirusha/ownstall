import { gql } from "@apollo/client";
import { useQuery } from "@apollo/client/react";
import { useParams } from "react-router-dom";

const GET_TENANT = gql`
  query GetTenantBySubdomain($subdomain: String!) {
    tenant(subdomain: $subdomain) {
      id
      name
      subdomain
      plan
      logoUrl
    }
  }
`;

export function useTenant() {
  const { subdomain = "" } = useParams<{ subdomain: string; }>();

  const { data, loading, error } = useQuery<{
    tenant?: {
      id: string;
      name: string;
      subdomain: string;
      plan: string;
      logoUrl: string | null;
    };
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
