






export const STALL_CATEGORIES = [
  "Art & prints",
  "Beauty & wellness",
  "Books & zines",
  "Ceramics & pottery",
  "Clothing & accessories",
  "Craft supplies",
  "Digital & downloads",
  "Food & drink",
  "Home & living",
  "Jewellery",
  "Music & audio",
  "Plants & garden",
  "Stationery & paper",
  "Toys & games",
  "Vintage & second-hand",
  "Other",
] as const;

export type StallCategory = (typeof STALL_CATEGORIES)[number];
