// Adds the app icon and Windows version info (Properties > Details) to the exe.
// Usage: node stamp.js <exe> <icon.ico> <version>
const fs = require("fs");
const ResEdit = require("resedit");
const PE = require("pe-library");

const [exePath, icoPath, version] = process.argv.slice(2);
const exe = PE.NtExecutable.from(fs.readFileSync(exePath));
const res = PE.NtExecutableResource.from(exe);

const ico = ResEdit.Data.IconFile.from(fs.readFileSync(icoPath));
ResEdit.Resource.IconGroupEntry.replaceIconsForResource(
  res.entries, 1, 1033, ico.icons.map((i) => i.data));

const v = ResEdit.Resource.VersionInfo.createEmpty();
const [a, b, c] = version.split(".").map(Number);
v.setFileVersion(a, b, c, 0, 1033);
v.setProductVersion(a, b, c, 0, 1033);
v.setStringValues({ lang: 1033, codepage: 1200 }, {
  CompanyName: "M&J Media",
  FileDescription: "OfficeToGoogle - open Office files in Google Docs, Sheets and Slides",
  ProductName: "OfficeToGoogle",
  InternalName: "OfficeToGoogle",
  OriginalFilename: "OfficeToGoogle.exe",
  LegalCopyright: "Copyright (c) 2026 M&J Media",
  FileVersion: version,
  ProductVersion: version,
});
v.outputToResourceEntries(res.entries);

res.outputResource(exe);
fs.writeFileSync(exePath, Buffer.from(exe.generate()));
console.log("stamped", exePath);
