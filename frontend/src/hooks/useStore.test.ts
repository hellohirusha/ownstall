import { readFileSync } from "fs";
import path from "path";
import { buildSchema, validate } from "graphql";
import { GET_PUBLIC_STORE } from "./useStore";

test("the public storefront lookup matches the backend GraphQL schema", () => {
  const schemaDirectory = path.resolve(__dirname, "../../../backend/graph");
  const schemaSource = ["schema.graphqls", "marketplace.graphqls"]
    .map((file) => readFileSync(path.join(schemaDirectory, file), "utf8"))
    .join("\n");
  const schema = buildSchema(schemaSource);

  expect(validate(schema, GET_PUBLIC_STORE)).toEqual([]);
});
