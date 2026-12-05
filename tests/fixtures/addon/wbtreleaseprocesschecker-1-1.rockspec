package = "wbtreleaseprocesschecker"
version = "1-1"
source = {
   url = "git+https://github.com/McTalian-WoW-Addons/wow-build-tools.git"
}
dependencies = {
   "lua >= 5.3",
   "busted >= 2.2",
   "cluacov >= 1.0"
}
build = {
   type = "builtin",
   modules = {}
}
