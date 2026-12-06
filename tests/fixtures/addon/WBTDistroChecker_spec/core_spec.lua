local function load(file, ns)
	assert(loadfile("WBTDistroChecker/" .. file))("WBTDistroChecker", ns)
end

describe("Core", function()
	local ns

	before_each(function()
		_G.CreateFrame = function()
			return { RegisterEvent = function() end, SetScript = function() end }
		end
		ns = {}
		load("locale/enUS.lua", ns)
		load("Core.lua", ns)
	end)

	it("greets in English", function()
		assert.are.equal("The distro check works.", ns.Greeting())
	end)
end)
