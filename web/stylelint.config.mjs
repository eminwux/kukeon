// Stylelint guards the console's tokens (#1950). A colour may be written only in the token file,
// web/packages/console/src/tokens.css: anywhere else a hex, named or functional colour fails the build.
// Font sizes, weights, z-index, radii, shadows and spacing use tokens too; spacing may still say 0 or a
// one-pixel hairline nudge (the width of a border). Development tooling only: nothing here ships in a package
// or in internal/webui/dist.
const colourFunctions = ["rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch", "color"];
const length = "(?<![\\w.#-])-?\\d*\\.?\\d+(px|r?em|pt)\\b";

export default {
  rules: {
    "color-no-hex": true,
    "color-named": "never",
    "function-disallowed-list": colourFunctions,
    "declaration-property-value-disallowed-list": {
      "font-size": [`/${length}/`, "/^(smaller|larger|xx?-small|small|medium|large|xx?-large)$/"],
      "font-weight": ["/^\\d+$/", "/^(normal|bold|bolder|lighter)$/"],
      "z-index": ["/^-?\\d+$/"],
      "/^border(-[a-z]+)*-radius$/": [`/${length}/`, "/\\d%/"],
      "box-shadow": [`/${length}/`],
      "/^(padding|margin)(-[a-z]+)*$|^(row-|column-)?gap$/": ["/(?<![\\w.#-])-?(?!1px\\b)\\d*\\.?\\d+(px|pt)\\b/"],
    },
  },
  overrides: [
    {
      files: ["packages/console/src/tokens.css"],
      rules: { "color-no-hex": null, "color-named": null, "function-disallowed-list": null, "declaration-property-value-disallowed-list": null },
    },
  ],
};
