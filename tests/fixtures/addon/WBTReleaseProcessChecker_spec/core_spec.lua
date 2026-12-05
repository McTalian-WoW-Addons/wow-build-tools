local function load(file, ns)
	assert(loadfile("WBTReleaseProcessChecker/" .. file))("WBTReleaseProcessChecker", ns)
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
		assert.are.equal("The release process works.", ns.Greeting())
	end)
end)
