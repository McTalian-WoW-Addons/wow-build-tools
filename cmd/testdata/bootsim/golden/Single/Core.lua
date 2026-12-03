local addonName, ns = ...
ns.name = addonName
print("loaded " .. addonName)
local frame = CreateFrame("Frame")
frame:RegisterEvent("ADDON_LOADED")
frame:RegisterEvent("PLAYER_ENTERING_WORLD")
frame:SetScript("OnEvent", function(_, event)
	if event == "PLAYER_ENTERING_WORLD" and ns.broken then
		error("boom on login")
	end
end)
