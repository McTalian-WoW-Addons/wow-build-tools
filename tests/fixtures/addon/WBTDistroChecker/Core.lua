local _, ns = ...

ns.version = "@project-version@"
ns.debug = false
--@debug@
ns.debug = true
--@end-debug@

function ns.Greeting()
	return ns.L["Greeting"]
end

local frame = CreateFrame("Frame")
frame:RegisterEvent("PLAYER_LOGIN")
frame:SetScript("OnEvent", function()
	print(ns.Greeting())
end)
