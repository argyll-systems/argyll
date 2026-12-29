local subtotal = quantity * unit_price
local tax = subtotal * 0.08
local shipping = quantity > 5 and 0.0 or 9.99
return {
	subtotal = subtotal,
	tax = tax,
	shipping = shipping,
	total = subtotal + tax + shipping
}
