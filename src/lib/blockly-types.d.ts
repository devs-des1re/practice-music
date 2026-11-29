type BlocklyApi = typeof import("blockly/core");

interface Window {
  Blockly?: BlocklyApi;
}
